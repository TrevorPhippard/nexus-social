package dbassets

import "embed"

//go:embed migrations/*.sql
var Migrations embed.FS

const SeedSQL = `
CREATE EXTENSION IF NOT EXISTS pgcrypto;

INSERT INTO users (id, email, username, password_hash, roles, created_at)
VALUES
  (
    'aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa',
    'ada@nexus.dev',
    'ada_lovelace',
    crypt('Password123!', gen_salt('bf', 10)),
    ARRAY['USER']::TEXT[],
    NOW() - INTERVAL '4 days'
  ),
  (
    'bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb',
    'grace@nexus.dev',
    'grace_hopper',
    crypt('Password123!', gen_salt('bf', 10)),
    ARRAY['USER']::TEXT[],
    NOW() - INTERVAL '3 days'
  )
ON CONFLICT (id) DO NOTHING;
`
