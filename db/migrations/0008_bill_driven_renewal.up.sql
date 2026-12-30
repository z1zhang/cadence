-- Next renewal is now derived from confirmed cycle bills and the running
-- period, not from a queued renewal counter or a recurrence anchor.

ALTER TABLE cadence_subscription
    DROP CONSTRAINT IF EXISTS subscriptions_pending_renewals_check;
ALTER TABLE cadence_subscription
    DROP CONSTRAINT IF EXISTS subscriptions_permanent_check;

ALTER TABLE cadence_subscription DROP COLUMN pending_renewals;

ALTER TABLE cadence_subscription ADD CONSTRAINT subscriptions_permanent_check
    CHECK (
        NOT permanent
        OR (
            auto_renew = false
            AND current_period_end IS NULL
        )
    );

-- Supports both the batched page hydration and the correlated renewal sort
-- without scanning every bill for a subscription in unrelated states.
CREATE INDEX payments_cycle_coverage_idx
    ON public.cadence_subscription_bill USING btree (workspace_id, subscription_id, billing_period_end DESC)
    WHERE record_type = 'charge'
      AND billing_kind = 'cycle'
      AND billing_period_end IS NOT NULL;
