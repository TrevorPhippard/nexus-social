package dbassets

import "embed"

//go:embed migrations/*.sql
var Migrations embed.FS

const SeedSQL = `
CREATE EXTENSION IF NOT EXISTS pgcrypto;

INSERT INTO friendships (user_id, friend_id, status, established_at)
VALUES
  ('aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa', 'bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb', 'ACCEPTED', NOW() - INTERVAL '3 days'),
  ('bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb', 'aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa', 'ACCEPTED', NOW() - INTERVAL '3 days')
ON CONFLICT (user_id, friend_id) DO NOTHING;
`
