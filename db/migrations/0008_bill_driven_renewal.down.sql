DROP INDEX IF EXISTS payments_cycle_coverage_idx;

ALTER TABLE cadence_subscription
    DROP CONSTRAINT IF EXISTS subscriptions_permanent_check;

ALTER TABLE cadence_subscription
    ADD COLUMN pending_renewals integer NOT NULL DEFAULT 0;
ALTER TABLE cadence_subscription
    ADD CONSTRAINT subscriptions_pending_renewals_check
    CHECK (pending_renewals >= 0);

ALTER TABLE cadence_subscription ADD CONSTRAINT subscriptions_permanent_check
    CHECK (
        NOT permanent
        OR (
            auto_renew = false
            AND current_period_end IS NULL
            AND pending_renewals = 0
        )
    );
