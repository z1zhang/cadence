-- This rollback recreates the previous scheme, but deleted rows cannot be
-- restored. All rows retained at rollback time are marked confirmed.

ALTER TABLE cadence_subscription_bill
    ADD COLUMN status character varying(20) DEFAULT 'confirmed' NOT NULL,
    ADD COLUMN voided_at timestamp with time zone;

-- Keep timestamp columns last if this migration is rolled back alone.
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

ALTER TABLE cadence_subscription_bill
    ADD CONSTRAINT payment_records_check1
    CHECK (status = 'confirmed' OR voided_at IS NOT NULL);
ALTER TABLE cadence_subscription_bill
    ADD CONSTRAINT payment_records_status_check
    CHECK (status IN ('confirmed', 'voided'));

DROP INDEX IF EXISTS payments_parent_idx;
DROP INDEX IF EXISTS payments_workspace_paid_at_idx;
DROP INDEX IF EXISTS payments_workspace_subscription_idx;

CREATE INDEX payments_parent_idx
    ON public.cadence_subscription_bill USING btree (parent_payment_id)
    WHERE status = 'confirmed';
CREATE INDEX payments_workspace_paid_at_idx
    ON public.cadence_subscription_bill USING btree (workspace_id, paid_at)
    WHERE status = 'confirmed';
CREATE INDEX payments_workspace_subscription_idx
    ON public.cadence_subscription_bill USING btree (workspace_id, subscription_id)
    WHERE status = 'confirmed';
