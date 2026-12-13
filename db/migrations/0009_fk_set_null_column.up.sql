-- Composite FKs need an explicit column list for ON DELETE SET NULL.
--
-- A bare SET NULL on (category_id, workspace_id) nulls BOTH columns,
-- including the NOT NULL workspace_id, so deleting a category or
-- payment method that still had subscriptions returned a 500. Null
-- only the optional reference column; workspace_id must stay intact.

ALTER TABLE subscription
    DROP CONSTRAINT subscriptions_category_id_workspace_id_fkey,
    ADD CONSTRAINT subscription_category_workspace_fkey
        FOREIGN KEY (category_id, workspace_id)
        REFERENCES category (id, workspace_id)
        ON DELETE SET NULL (category_id);

ALTER TABLE subscription
    DROP CONSTRAINT subscriptions_payment_method_id_workspace_id_fkey,
    ADD CONSTRAINT subscription_payment_method_workspace_fkey
        FOREIGN KEY (payment_method_id, workspace_id)
        REFERENCES payment_method (id, workspace_id)
        ON DELETE SET NULL (payment_method_id);