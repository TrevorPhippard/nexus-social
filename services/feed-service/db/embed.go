package dbassets

import "embed"

//go:embed migrations/*.sql
var Migrations embed.FS

const SeedSQL = `
CREATE EXTENSION IF NOT EXISTS pgcrypto;

INSERT INTO posts (id, author_id, content, media_key, like_count, comment_count, created_at)
VALUES
  (
    '11111111-1111-4111-8111-111111111101',
    'aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa',
    'Transactional outbox + FOR UPDATE SKIP LOCKED guarantees zero lost domain events across Postgres commits and Kafka brokers.',
    'media/aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa/analytical-notes.png',
    1,
    0,
    NOW() - INTERVAL '5 hours'
  )
ON CONFLICT (id) DO NOTHING;
`
