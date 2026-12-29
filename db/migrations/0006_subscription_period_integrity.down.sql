ALTER TABLE cadence_subscription DROP CONSTRAINT IF EXISTS subscriptions_period_check;
ALTER TABLE cadence_subscription DROP CONSTRAINT IF EXISTS subscriptions_permanent_check;

ALTER TABLE cadence_subscription ALTER COLUMN current_period_start DROP NOT NULL;

ALTER TABLE cadence_subscription ADD COLUMN next_billing_date timestamp with time zone;

-- Best-effort restoration for rollback: rebuild the stored date for live
-- auto-renewing subscriptions. Manual and archived rows keep it NULL.
UPDATE cadence_subscription
SET next_billing_date = current_period_end
WHERE permanent = false
  AND auto_renew = true
  AND cancel_at_period_end = false
  AND status IN ('active', 'trial')
  AND current_period_end IS NOT NULL;

CREATE INDEX subscriptions_next_billing_idx
    ON public.cadence_subscription USING btree (workspace_id, next_billing_date)
    WHERE status IN ('trial', 'active');

-- Keep timestamp columns last when rolling back to the previous schema.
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
    CHECK (
        NOT permanent
        OR (
            auto_renew = false
            AND current_period_end IS NULL
            AND next_billing_date IS NULL
        )
    );
