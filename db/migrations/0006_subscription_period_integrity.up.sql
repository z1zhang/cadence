-- Remove the stored next-billing date. The next renewal date is derived from
-- the current period, renewal state, cancellation intent and queued prepaid
-- cycles. The stored copy could drift from those fields and had no single
-- source of truth.

-- A permanent subscription has no future renewal queue.
UPDATE cadence_subscription
SET pending_renewals = 0
WHERE permanent AND pending_renewals <> 0;

-- Fail loudly with an actionable message instead of leaving a dirty migration
-- when legacy rows cannot satisfy the stronger period invariants.
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM cadence_subscription
        WHERE current_period_start IS NULL
    ) THEN
        RAISE EXCEPTION 'cadence_subscription contains rows with NULL current_period_start';
    END IF;
    IF EXISTS (
        SELECT 1 FROM cadence_subscription
        WHERE NOT permanent AND current_period_end IS NULL
    ) THEN
        RAISE EXCEPTION 'cadence_subscription contains recurring rows with NULL current_period_end';
    END IF;
    IF EXISTS (
        SELECT 1 FROM cadence_subscription
        WHERE current_period_end IS NOT NULL
          AND current_period_end <= current_period_start
    ) THEN
        RAISE EXCEPTION 'cadence_subscription contains rows whose current_period_end is not after current_period_start';
    END IF;
END $$;

ALTER TABLE cadence_subscription DROP CONSTRAINT IF EXISTS subscriptions_permanent_check;
DROP INDEX IF EXISTS subscriptions_next_billing_idx;
ALTER TABLE cadence_subscription DROP COLUMN next_billing_date;

ALTER TABLE cadence_subscription ALTER COLUMN current_period_start SET NOT NULL;

ALTER TABLE cadence_subscription ADD CONSTRAINT subscriptions_period_check
    CHECK (
        permanent
        OR (
            current_period_end IS NOT NULL
            AND current_period_end > current_period_start
        )
    );

ALTER TABLE cadence_subscription ADD CONSTRAINT subscriptions_permanent_check
    CHECK (
        NOT permanent
        OR (
            auto_renew = false
            AND current_period_end IS NULL
            AND pending_renewals = 0
        )
    );
