package relay

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nexus-social/pkg/observability"
	"github.com/segmentio/kafka-go"
)

const (
	defaultBatchSize = 50
	maxRetries       = 10
)

// OutboxRecord represents an unpublished row locked from an outbox table.
type OutboxRecord struct {
	ID          pgtype.UUID
	AggregateID string
	Topic       string
	Payload     []byte
}

// Publisher abstracts publishing messages to Kafka.
type Publisher interface {
	Publish(ctx context.Context, topic, key string, payload []byte) error
}

// KafkaPublisher publishes CloudEvents payloads via kafka-go Writer.
type KafkaPublisher struct {
	writer *kafka.Writer
}

// NewKafkaPublisher constructs a KafkaPublisher with auto topic creation enabled.
func NewKafkaPublisher(brokers []string) *KafkaPublisher {
	return &KafkaPublisher{
		writer: &kafka.Writer{
			Addr:                   kafka.TCP(brokers...),
			Balancer:               &kafka.LeastBytes{},
			AllowAutoTopicCreation: true,
			RequiredAcks:           kafka.RequireOne,
			BatchTimeout:           10 * time.Millisecond,
		},
	}
}

func (k *KafkaPublisher) Publish(ctx context.Context, topic, key string, payload []byte) error {
	return k.writer.WriteMessages(ctx, kafka.Message{
		Topic: topic,
		Key:   []byte(key),
		Value: payload,
	})
}

func (k *KafkaPublisher) Close() error {
	return k.writer.Close()
}

// BatchStore abstracts fetching and acknowledging outbox rows within a transaction.
type BatchStore interface {
	ProcessBatch(ctx context.Context, limit int, fn func(records []OutboxRecord) (succeeded []pgtype.UUID, failed map[pgtype.UUID]string)) (int, error)
}

// PGOutboxStore implements BatchStore using PostgreSQL FOR UPDATE SKIP LOCKED.
type PGOutboxStore struct {
	pool *pgxpool.Pool
}

// NewPGOutboxStore constructs a PGOutboxStore.
func NewPGOutboxStore(pool *pgxpool.Pool) *PGOutboxStore {
	return &PGOutboxStore{pool: pool}
}

func (s *PGOutboxStore) ProcessBatch(
	ctx context.Context,
	limit int,
	fn func(records []OutboxRecord) (succeeded []pgtype.UUID, failed map[pgtype.UUID]string),
) (int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	rows, err := tx.Query(ctx, `
		SELECT id, aggregate_id, topic, payload
		FROM outbox
		WHERE processed_at IS NULL AND retry_count < $1
		ORDER BY created_at ASC
		LIMIT $2
		FOR UPDATE SKIP LOCKED
	`, maxRetries, limit)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "42P01" {
			// Table does not exist in this database; treat as empty.
			return 0, nil
		}
		return 0, err
	}

	var records []OutboxRecord
	for rows.Next() {
		var r OutboxRecord
		if err := rows.Scan(&r.ID, &r.AggregateID, &r.Topic, &r.Payload); err != nil {
			rows.Close()
			return 0, err
		}
		records = append(records, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()

	if len(records) == 0 {
		return 0, tx.Commit(ctx)
	}

	succeeded, failed := fn(records)
	for _, id := range succeeded {
		if _, err := tx.Exec(ctx, `UPDATE outbox SET processed_at = NOW(), last_error = NULL WHERE id = $1`, id); err != nil {
			return 0, err
		}
	}
	for id, errMsg := range failed {
		if _, err := tx.Exec(ctx, `UPDATE outbox SET retry_count = retry_count + 1, last_error = $2 WHERE id = $1`, id, errMsg); err != nil {
			return 0, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return len(records), nil
}

// Relay polls a single database's outbox table and publishes events to Kafka.
type Relay struct {
	name      string
	store     BatchStore
	publisher Publisher
	metrics   *observability.Metrics
	logger    *slog.Logger
	batchSize int
}

// NewRelay constructs a Relay for a named database source.
func NewRelay(name string, store BatchStore, publisher Publisher, metrics *observability.Metrics, logger *slog.Logger) *Relay {
	return &Relay{
		name:      name,
		store:     store,
		publisher: publisher,
		metrics:   metrics,
		logger:    logger,
		batchSize: defaultBatchSize,
	}
}

// RelayOnce polls and publishes one batch of outbox records.
func (r *Relay) RelayOnce(ctx context.Context) (int, error) {
	return r.store.ProcessBatch(ctx, r.batchSize, func(records []OutboxRecord) ([]pgtype.UUID, map[pgtype.UUID]string) {
		succeeded := make([]pgtype.UUID, 0, len(records))
		failed := make(map[pgtype.UUID]string)

		for _, rec := range records {
			if err := r.publisher.Publish(ctx, rec.Topic, rec.AggregateID, rec.Payload); err != nil {
				r.logger.Error("failed to publish outbox event", "source", r.name, "topic", rec.Topic, "error", err)
				if r.metrics != nil {
					r.metrics.KafkaPublishErrors.WithLabelValues(rec.Topic).Inc()
				}
				failed[rec.ID] = err.Error()
				continue
			}
			if r.metrics != nil {
				r.metrics.KafkaMessagesPublished.WithLabelValues(rec.Topic).Inc()
			}
			succeeded = append(succeeded, rec.ID)
		}
		return succeeded, failed
	})
}

// Run polls continuously until ctx is cancelled.
func (r *Relay) Run(ctx context.Context, interval time.Duration) {
	r.logger.Info("starting outbox relay worker", "source", r.name, "interval", interval.String())
	for {
		if ctx.Err() != nil {
			return
		}
		count, err := r.RelayOnce(ctx)
		if err != nil {
			r.logger.Warn("outbox relay batch error", "source", r.name, "error", err)
		}
		if count >= r.batchSize {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}
