package relay

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

type memBatchStore struct {
	records   []OutboxRecord
	processed map[pgtype.UUID]bool
	failed    map[pgtype.UUID]string
}

func (m *memBatchStore) ProcessBatch(
	_ context.Context,
	limit int,
	fn func(records []OutboxRecord) (succeeded []pgtype.UUID, failed map[pgtype.UUID]string),
) (int, error) {
	if len(m.records) == 0 {
		return 0, nil
	}
	n := len(m.records)
	if n > limit {
		n = limit
	}
	batch := m.records[:n]
	succ, fail := fn(batch)
	for _, id := range succ {
		m.processed[id] = true
	}
	for id, msg := range fail {
		m.failed[id] = msg
	}
	return len(batch), nil
}

type fakePublisher struct {
	failTopic string
	published []string
}

func (f *fakePublisher) Publish(_ context.Context, topic, _ string, _ []byte) error {
	if topic == f.failTopic {
		return errors.New("broker unavailable")
	}
	f.published = append(f.published, topic)
	return nil
}

func TestRelayOnceSuccessAndFailureTracking(t *testing.T) {
	id1 := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	id2 := pgtype.UUID{Bytes: uuid.New(), Valid: true}

	store := &memBatchStore{
		records: []OutboxRecord{
			{ID: id1, AggregateID: "u1", Topic: "user.created", Payload: []byte(`{"id":"1"}`)},
			{ID: id2, AggregateID: "p1", Topic: "broken.topic", Payload: []byte(`{"id":"2"}`)},
		},
		processed: make(map[pgtype.UUID]bool),
		failed:    make(map[pgtype.UUID]string),
	}
	pub := &fakePublisher{failTopic: "broken.topic"}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	r := NewRelay("auth_db", store, pub, nil, logger)
	n, err := r.RelayOnce(context.Background())
	require.NoError(t, err)
	require.Equal(t, 2, n)
	require.True(t, store.processed[id1])
	require.False(t, store.processed[id2])
	require.Equal(t, "broker unavailable", store.failed[id2])
	require.Equal(t, []string{"user.created"}, pub.published)
}
