-- Refunds were forbidden from carrying subscription_id (0003), so a refund
-- showed up as "not linked to a subscription" in the UI and its negative
-- amount landed in "Uncategorized" in the analytics breakdown.
--
-- A refund belongs to the same subscription as the charge it reverses, so
-- drop the restriction, copy the parent's subscription for new refunds
-- (payment.CreateRefund), and backfill the existing rows.

ALTER TABLE payment_record
    DROP CONSTRAINT IF EXISTS payment_records_check2;

UPDATE payment_record AS r
SET subscription_id = p.subscription_id,
    payment_method_id = COALESCE(r.payment_method_id, p.payment_method_id)
FROM payment_record AS p
WHERE r.parent_payment_id = p.id
  AND r.record_type = 'refund'
  AND r.subscription_id IS NULL;
