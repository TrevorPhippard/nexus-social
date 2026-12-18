package dbinit

import (
	"context"
	"fmt"
	"hash/fnv"
	"io/fs"
	"log/slog"
	"net/url"
	"path"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const outboxDDL = `
CREATE EXTENSION IF NOT EXISTS "pgcrypto";

CREATE TABLE IF NOT EXISTS outbox (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    aggregate_type VARCHAR(64) NOT NULL,
    aggregate_id VARCHAR(128) NOT NULL,
    event_type VARCHAR(128) NOT NULL,
    topic VARCHAR(128) NOT NULL,
    payload JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    processed_at TIMESTAMPTZ,
    retry_count INT NOT NULL DEFAULT 0,
    last_error TEXT
);

CREATE INDEX IF NOT EXISTS idx_outbox_unprocessed ON outbox (created_at ASC) WHERE processed_at IS NULL;
`

// EnsureDatabase connects to the maintenance "postgres" database and creates the target database if missing.
func EnsureDatabase(ctx context.Context, dsn string) error {
	maintDSN, dbName, err := maintenanceDSN(dsn)
	if err != nil {
		return err
	}
	if dbName == "" || dbName == "postgres" {
		return nil
	}

	conn, err := pgx.Connect(ctx, maintDSN)
	if err != nil {
		return fmt.Errorf("connect maintenance db: %w", err)
	}
	defer func() {
		_ = conn.Close(ctx)
	}()

	lockID := hashLockID("createdb:" + dbName)
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", lockID); err != nil {
		return fmt.Errorf("acquire createdb lock: %w", err)
	}
	defer func() {
		_, _ = conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", lockID)
	}()

	var exists bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", dbName).Scan(&exists); err != nil {
		return fmt.Errorf("check database %q: %w", dbName, err)
	}
	if !exists {
		if _, err := conn.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{dbName}.Sanitize()); err != nil {
			return fmt.Errorf("create database %q: %w", dbName, err)
		}
	}
	return nil
}

// Bootstrap runs sorted *.sql migrations from migrationsFS and executes seedSQL if seedCheckTable is empty.
func Bootstrap(
	ctx context.Context,
	pool *pgxpool.Pool,
	lockName string,
	migrationsFS fs.FS,
	migrationsDir string,
	seedCheckTable string,
	seedSQL string,
	logger *slog.Logger,
) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire db connection: %w", err)
	}
	defer conn.Release()

	lockID := hashLockID("migrate:" + lockName)
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", lockID); err != nil {
		return fmt.Errorf("acquire migration lock: %w", err)
	}
	defer func() {
		_, _ = conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", lockID)
	}()

	files, err := sortedSQLFiles(migrationsFS, migrationsDir)
	if err != nil {
		return fmt.Errorf("list migrations: %w", err)
	}

	for _, filePath := range files {
		raw, err := fs.ReadFile(migrationsFS, filePath)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", filePath, err)
		}
		if strings.TrimSpace(string(raw)) == "" {
			continue
		}
		if _, err := conn.Exec(ctx, string(raw)); err != nil {
			return fmt.Errorf("apply migration %s: %w", filePath, err)
		}
		if logger != nil {
			logger.Info("applied database migration", "target", lockName, "file", path.Base(filePath))
		}
	}

	if seedCheckTable != "" && strings.TrimSpace(seedSQL) != "" {
		var hasRows bool
		query := "SELECT EXISTS (SELECT 1 FROM " + pgx.Identifier{seedCheckTable}.Sanitize() + " LIMIT 1)"
		if err := conn.QueryRow(ctx, query).Scan(&hasRows); err != nil {
			return fmt.Errorf("check empty table %s: %w", seedCheckTable, err)
		}
		if !hasRows {
			if _, err := conn.Exec(ctx, seedSQL); err != nil {
				return fmt.Errorf("seed mock data into %s: %w", seedCheckTable, err)
			}
			if logger != nil {
				logger.Info("seeded mock data", "target", lockName, "table", seedCheckTable)
			}
		}
	}
	return nil
}

// EnsureOutboxTable creates the outbox table and unprocessed index if they do not already exist.
func EnsureOutboxTable(ctx context.Context, pool *pgxpool.Pool, lockName string, logger *slog.Logger) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire db connection: %w", err)
	}
	defer conn.Release()

	lockID := hashLockID("migrate:" + lockName)
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", lockID); err != nil {
		return fmt.Errorf("acquire outbox lock: %w", err)
	}
	defer func() {
		_, _ = conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", lockID)
	}()

	if _, err := conn.Exec(ctx, outboxDDL); err != nil {
		return fmt.Errorf("ensure outbox table on %s: %w", lockName, err)
	}
	if logger != nil {
		logger.Info("ensured outbox table exists", "target", lockName)
	}
	return nil
}

func maintenanceDSN(dsn string) (string, string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return "", "", fmt.Errorf("parse database url: %w", err)
	}
	dbName := strings.TrimPrefix(u.Path, "/")
	u.Path = "/postgres"
	return u.String(), dbName, nil
}

func sortedSQLFiles(fsys fs.FS, dir string) ([]string, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			files = append(files, path.Join(dir, e.Name()))
		}
	}
	sort.Strings(files)
	return files, nil
}

func hashLockID(name string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(name))
	return int64(h.Sum64() & 0x7fffffffffffffff)
}
