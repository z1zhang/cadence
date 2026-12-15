-- Restore display_name and the required email column.

DROP INDEX IF EXISTS users_user_name_unique;
ALTER TABLE cadence_user DROP CONSTRAINT IF EXISTS users_user_name_check;

UPDATE cadence_user
SET email = 'user_' || replace(id::text, '-', '') || '@invalid.local'
WHERE email IS NULL OR BTRIM(email) = '';

ALTER TABLE cadence_user ALTER COLUMN email SET NOT NULL;
ALTER TABLE cadence_user ALTER COLUMN user_name SET DEFAULT '';
ALTER TABLE cadence_user RENAME COLUMN user_name TO display_name;
