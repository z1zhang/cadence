ALTER TABLE subscription
    DROP CONSTRAINT subscription_payment_method_workspace_fkey,
    ADD CONSTRAINT subscriptions_payment_method_id_workspace_id_fkey
        FOREIGN KEY (payment_method_id, workspace_id)
        REFERENCES payment_method (id, workspace_id)
        ON DELETE SET NULL;

ALTER TABLE subscription
    DROP CONSTRAINT subscription_category_workspace_fkey,
    ADD CONSTRAINT subscriptions_category_id_workspace_id_fkey
        FOREIGN KEY (category_id, workspace_id)
        REFERENCES category (id, workspace_id)
        ON DELETE SET NULL;