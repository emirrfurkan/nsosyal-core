ALTER TABLE users
    DROP CONSTRAINT IF EXISTS users_role_check,
    DROP COLUMN IF EXISTS role,
    DROP COLUMN IF EXISTS password_hash;
