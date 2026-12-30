-- Payments are now deleted instead of being retained with a voided state.
-- Remove legacy voided refunds first, then refuse to silently drop a
-- confirmed refund whose parent is a voided charge (an inconsistent state
-- the application should not have produced).
DELETE FROM cadence_subscription_bill
WHERE status = 'voided'
  AND parent_payment_id IS NOT NULL;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1
        FROM cadence_subscription_bill child
        JOIN cadence_subscription_bill parent ON parent.id = child.parent_payment_id
        WHERE parent.status = 'voided'
    ) THEN
        RAISE EXCEPTION 'voided charges with remaining refunds cannot be deleted automatically';
    END IF;
END $$;

DELETE FROM cadence_subscription_bill
WHERE status = 'voided';

-- Replace the partial indexes with equivalent indexes for the table's new
-- invariant: every retained row is an active bill.
DROP INDEX IF EXISTS payments_parent_idx;
DROP INDEX IF EXISTS payments_workspace_paid_at_idx;
DROP INDEX IF EXISTS payments_workspace_subscription_idx;

ALTER TABLE cadence_subscription_bill
    DROP CONSTRAINT IF EXISTS payment_records_check1;
ALTER TABLE cadence_subscription_bill
    DROP CONSTRAINT IF EXISTS payment_records_status_check;

ALTER TABLE cadence_subscription_bill
    DROP COLUMN status,
    DROP COLUMN voided_at;

CREATE INDEX payments_parent_idx
    ON public.cadence_subscription_bill USING btree (parent_payment_id);
CREATE INDEX payments_workspace_paid_at_idx
    ON public.cadence_subscription_bill USING btree (workspace_id, paid_at);
CREATE INDEX payments_workspace_subscription_idx
    ON public.cadence_subscription_bill USING btree (workspace_id, subscription_id);
