ALTER TABLE users
    ADD COLUMN IF NOT EXISTS follower_count  INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS following_count INT NOT NULL DEFAULT 0;

ALTER TABLE users
    DROP CONSTRAINT IF EXISTS users_follower_count_nonneg,
    DROP CONSTRAINT IF EXISTS users_following_count_nonneg;

ALTER TABLE users
    ADD CONSTRAINT users_follower_count_nonneg  CHECK (follower_count >= 0),
    ADD CONSTRAINT users_following_count_nonneg CHECK (following_count >= 0);

CREATE TABLE IF NOT EXISTS follows (
    follower_id UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    followee_id UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT follows_pkey PRIMARY KEY (follower_id, followee_id),
    CONSTRAINT follows_no_self_follow CHECK (follower_id <> followee_id)
);

-- Index on followee_id (+ cursor sort columns) for fast GET /users/{id}/followers
CREATE INDEX IF NOT EXISTS follows_followee_created_idx
    ON follows (followee_id, created_at DESC, follower_id DESC);

-- Index on follower_id (+ cursor sort columns) for fast GET /users/{id}/following
CREATE INDEX IF NOT EXISTS follows_follower_created_idx
    ON follows (follower_id, created_at DESC, followee_id DESC);
