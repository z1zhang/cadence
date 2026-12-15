-- Permanent subscriptions have no billing cycle, no current-period end and
-- no next renewal. Keep the timestamp columns last after adding the flag.

ALTER TABLE cadence_subscription ADD COLUMN permanent boolean NOT NULL DEFAULT false;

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

ALTER TABLE cadence_subscription ADD CONSTRAINT subscriptions_permanent_check
    CHECK (NOT permanent OR (
        auto_renew = false
        AND current_period_end IS NULL
        AND next_billing_date IS NULL
    ));
