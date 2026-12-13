-- Restore the original composite foreign key (the pre-0009 shape).
-- Running this with rows whose payment_method_id is already NULL is safe;
-- rows that still point at a live payment method are unaffected.

ALTER TABLE payment_record
    DROP CONSTRAINT payment_record_payment_method_workspace_fkey,
    ADD CONSTRAINT payment_records_payment_method_id_workspace_id_fkey
        FOREIGN KEY (payment_method_id, workspace_id)
        REFERENCES payment_method (id, workspace_id)
        ON DELETE SET NULL;
