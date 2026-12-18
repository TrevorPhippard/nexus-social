package dbassets

import "embed"

//go:embed migrations/*.sql
var Migrations embed.FS

const SeedSQL = `
CREATE EXTENSION IF NOT EXISTS pgcrypto;

INSERT INTO user_profiles (user_id, username, display_name, bio, avatar_url, photos, updated_at)
VALUES
  (
    'aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa',
    'ada_lovelace',
    'Ada Lovelace',
    'Algorithmic pioneer designing analytical engines and symbolic computation.',
    'avatars/aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa/ada-avatar.png',
    ARRAY['media/aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa/analytical-notes.png']::TEXT[],
    NOW() - INTERVAL '2 days'
  ),
  (
    'bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb',
    'grace_hopper',
    'Grace Hopper',
    'Compiler architect and advocate for high-level languages.',
    'avatars/bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb/grace-avatar.png',
    ARRAY[]::TEXT[],
    NOW() - INTERVAL '1 day'
  )
ON CONFLICT (user_id) DO NOTHING;
`
