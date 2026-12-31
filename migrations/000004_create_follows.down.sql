DROP TABLE IF EXISTS follows;

ALTER TABLE users
    DROP CONSTRAINT IF EXISTS users_follower_count_nonneg,
    DROP CONSTRAINT IF EXISTS users_following_count_nonneg,
    DROP COLUMN IF EXISTS follower_count,
    DROP COLUMN IF EXISTS following_count;
