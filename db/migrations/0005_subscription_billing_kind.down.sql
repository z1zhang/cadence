ALTER TABLE cadence_subscription_bill
    DROP CONSTRAINT payment_records_billing_kind_period_check;
ALTER TABLE cadence_subscription_bill
    DROP CONSTRAINT payment_records_billing_kind_check;
ALTER TABLE cadence_subscription_bill
    DROP COLUMN service_period_end,
    DROP COLUMN service_period_start,
    DROP COLUMN billing_kind;
