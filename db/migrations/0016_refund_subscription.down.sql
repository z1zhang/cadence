-- Restore the original invariant (refunds have no subscription). This can
-- only run when no refund references a subscription; clear them first.

UPDATE payment_record
SET subscription_id = NULL
WHERE record_type = 'refund' AND subscription_id IS NOT NULL;

ALTER TABLE payment_record
    ADD CONSTRAINT payment_records_check2
        CHECK (record_type = 'charge' OR subscription_id IS NULL);
