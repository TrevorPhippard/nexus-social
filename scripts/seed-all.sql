\connect auth_db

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

\connect profile_db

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

\connect social_db

CREATE EXTENSION IF NOT EXISTS pgcrypto;

INSERT INTO friendships (user_id, friend_id, status, established_at)
VALUES
  ('aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa', 'bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb', 'ACCEPTED', NOW() - INTERVAL '3 days'),
  ('bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb', 'aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa', 'ACCEPTED', NOW() - INTERVAL '3 days')
ON CONFLICT (user_id, friend_id) DO NOTHING;

\connect feed_db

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
