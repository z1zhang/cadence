-- Early renewals are queued until the current period ends. Count how many
-- future periods the user has already paid for.
ALTER TABLE cadence_subscription ADD COLUMN pending_renewals integer NOT NULL DEFAULT 0;

ALTER TABLE cadence_subscription ADD CONSTRAINT subscriptions_pending_renewals_check
    CHECK (pending_renewals >= 0);

-- Keep timestamp columns last after adding the new field.
ALTER TABLE cadence_subscription
    ADD COLUMN created_at_tmp timestamptz,
    ADD COLUMN updated_at_tmp timestamptz;

UPDATE cadence_subscription
SET created_at_tmp = created_at,
    updated_at_tmp = updated_at;

ALTER TABLE cadence_subscription
    ALTER COLUMN created_at_tmp SET DEFAULT now(),
    ALTER COLUMN created_at_tmp SET NOT NULL,
    ALTER COLUMN updated_at_tmp SET DEFAULT now(),
    ALTER COLUMN updated_at_tmp SET NOT NULL;

ALTER TABLE cadence_subscription
    DROP COLUMN created_at,
    DROP COLUMN updated_at;

ALTER TABLE cadence_subscription
    RENAME COLUMN created_at_tmp TO created_at;
ALTER TABLE cadence_subscription
    RENAME COLUMN updated_at_tmp TO updated_at;
