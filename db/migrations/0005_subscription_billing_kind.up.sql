-- Billing kinds and plan-change service periods.
--
-- cycle:       a normal subscription billing period
-- adjustment:  a plan-change charge attached to an existing billing cycle
-- one_time:    a charge without a subscription billing period
ALTER TABLE cadence_subscription_bill
    ADD COLUMN billing_kind character varying(20) NOT NULL DEFAULT 'cycle',
    ADD COLUMN service_period_start timestamptz,
    ADD COLUMN service_period_end timestamptz;

-- Existing charges without a billing period are one-time charges.
UPDATE cadence_subscription_bill
SET billing_kind = 'one_time',
    billing_period_start = NULL,
    billing_period_end = NULL
WHERE record_type = 'charge'
  AND (billing_period_start IS NULL OR billing_period_end IS NULL);

-- Refunds inherit their parent charge's cycle and kind.
UPDATE cadence_subscription_bill AS child
SET billing_kind = parent.billing_kind,
    billing_period_start = parent.billing_period_start,
    billing_period_end = parent.billing_period_end
FROM cadence_subscription_bill AS parent
WHERE child.parent_payment_id = parent.id
  AND child.record_type = 'refund';

ALTER TABLE cadence_subscription_bill
    ADD CONSTRAINT payment_records_billing_kind_check
    CHECK (billing_kind IN ('cycle', 'adjustment', 'one_time'));

ALTER TABLE cadence_subscription_bill
    ADD CONSTRAINT payment_records_billing_kind_period_check
    CHECK (
        (
            billing_kind = 'one_time'
            AND billing_period_start IS NULL
            AND billing_period_end IS NULL
            AND service_period_start IS NULL
            AND service_period_end IS NULL
        )
        OR (
            billing_kind = 'cycle'
            AND billing_period_start IS NOT NULL
            AND billing_period_end IS NOT NULL
            AND billing_period_start < billing_period_end
            AND service_period_start IS NULL
            AND service_period_end IS NULL
        )
        OR (
            billing_kind = 'adjustment'
            AND billing_period_start IS NOT NULL
            AND billing_period_end IS NOT NULL
            AND billing_period_start < billing_period_end
            AND service_period_start IS NOT NULL
            AND service_period_end IS NOT NULL
            AND service_period_start < service_period_end
            AND service_period_start >= billing_period_start
            AND service_period_end <= billing_period_end
        )
    );

-- Keep timestamp columns last after adding the new fields.
ALTER TABLE cadence_subscription_bill
    ADD COLUMN created_at_tmp timestamptz,
    ADD COLUMN updated_at_tmp timestamptz;

UPDATE cadence_subscription_bill
SET created_at_tmp = created_at,
    updated_at_tmp = updated_at;

ALTER TABLE cadence_subscription_bill
    ALTER COLUMN created_at_tmp SET DEFAULT now(),
    ALTER COLUMN created_at_tmp SET NOT NULL,
    ALTER COLUMN updated_at_tmp SET DEFAULT now(),
    ALTER COLUMN updated_at_tmp SET NOT NULL;

ALTER TABLE cadence_subscription_bill
    DROP COLUMN created_at,
    DROP COLUMN updated_at;

ALTER TABLE cadence_subscription_bill
    RENAME COLUMN created_at_tmp TO created_at;
ALTER TABLE cadence_subscription_bill
    RENAME COLUMN updated_at_tmp TO updated_at;
