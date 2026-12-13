-- payment_record had the same composite-FK bug migration 0009 fixed on
-- subscription: a bare ON DELETE SET NULL nulls BOTH (payment_method_id,
-- workspace_id), and payment_record.workspace_id is NOT NULL, so deleting
-- a payment method that any payment still references failed with a 23502
-- and surfaced as a 500.
--
-- Null only the optional reference column; workspace_id must stay intact.

ALTER TABLE payment_record
    DROP CONSTRAINT payment_records_payment_method_id_workspace_id_fkey,
    ADD CONSTRAINT payment_record_payment_method_workspace_fkey
        FOREIGN KEY (payment_method_id, workspace_id)
        REFERENCES payment_method (id, workspace_id)
        ON DELETE SET NULL (payment_method_id);
