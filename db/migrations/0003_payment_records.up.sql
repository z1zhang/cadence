-- Payment records (plan §4.4 + v1.1 refund model).
--
-- A payment is an actually-paid amount. Charges and refunds are both
-- rows here, linked by parent_payment_id. Immutable fields
-- (amount, currency, paid_at, exchange snapshot) are never updated;
-- corrections void the record and create a new one.

CREATE TABLE payment_records (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id         UUID         NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    -- Composite FK: a payment may only reference a subscription of its
    -- OWN workspace; RESTRICT because archived history must never be
    -- cascade-deleted away (plan §12.9).
    subscription_id      UUID,
    record_type          VARCHAR(10)  NOT NULL DEFAULT 'charge'
                         CHECK (record_type IN ('charge', 'refund')),
    -- A refund must point at its original charge.
    parent_payment_id    UUID,
    amount               NUMERIC(20,6) NOT NULL CHECK (amount > 0),
    currency             CHAR(3)      NOT NULL,
    paid_at              TIMESTAMPTZ  NOT NULL,
    payment_method_id    UUID,
    transaction_id       VARCHAR(255),
    billing_period_start TIMESTAMPTZ,
    billing_period_end   TIMESTAMPTZ,
    status               VARCHAR(20)  NOT NULL DEFAULT 'confirmed'
                         CHECK (status IN ('confirmed', 'voided')),
    notes                TEXT         NOT NULL DEFAULT '',
    -- Exchange snapshot at payment time; never rewritten (plan §4.7).
    base_amount          NUMERIC(20,6),
    base_currency        CHAR(3),
    exchange_rate        NUMERIC(30,12),
    voided_at            TIMESTAMPTZ,
    created_at           TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ  NOT NULL DEFAULT now(),

    UNIQUE (id, workspace_id),

    CHECK (record_type = 'charge' OR parent_payment_id IS NOT NULL),
    CHECK (status = 'confirmed' OR voided_at IS NOT NULL),
    CHECK (record_type = 'charge' OR subscription_id IS NULL),

    FOREIGN KEY (subscription_id, workspace_id)
        REFERENCES subscriptions (id, workspace_id) ON DELETE RESTRICT,
    FOREIGN KEY (payment_method_id, workspace_id)
        REFERENCES payment_methods (id, workspace_id) ON DELETE SET NULL,
    FOREIGN KEY (parent_payment_id, workspace_id)
        REFERENCES payment_records (id, workspace_id) ON DELETE RESTRICT
);

CREATE INDEX payments_workspace_paid_at_idx
    ON payment_records (workspace_id, paid_at)
    WHERE status = 'confirmed';
CREATE INDEX payments_workspace_subscription_idx
    ON payment_records (workspace_id, subscription_id)
    WHERE status = 'confirmed';
CREATE INDEX payments_parent_idx
    ON payment_records (parent_payment_id)
    WHERE status = 'confirmed';
