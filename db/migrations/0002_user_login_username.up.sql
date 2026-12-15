-- Users log in with a username instead of an email.
-- Email becomes optional, while the username is required and unique
-- (case-insensitive).

ALTER TABLE cadence_user RENAME COLUMN display_name TO user_name;
ALTER TABLE cadence_user ALTER COLUMN user_name DROP DEFAULT;

-- Existing display names may be empty or duplicated. Keep readable names
-- where possible, fall back to the email local part or user id, and
-- disambiguate collisions with the user id.
UPDATE cadence_user SET user_name = BTRIM(user_name);

UPDATE cadence_user
SET user_name = COALESCE(
    NULLIF(BTRIM(user_name), ''),
    NULLIF(split_part(email, '@', 1), ''),
    'user_' || replace(id::text, '-', '')
)
WHERE BTRIM(user_name) = '';

WITH duplicates AS (
    SELECT id,
           row_number() OVER (PARTITION BY lower(user_name) ORDER BY created_at, id) AS rn
    FROM cadence_user
)
UPDATE cadence_user u
SET user_name = left(u.user_name, 67) || '_' || replace(u.id::text, '-', '')
FROM duplicates d
WHERE u.id = d.id AND d.rn > 1;

ALTER TABLE cadence_user
    ADD CONSTRAINT users_user_name_check CHECK (BTRIM(user_name) <> '');

CREATE UNIQUE INDEX users_user_name_unique ON cadence_user (lower(user_name));

ALTER TABLE cadence_user ALTER COLUMN email DROP NOT NULL;
