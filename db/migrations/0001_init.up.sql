-- SubTrack initial schema: users, sessions, workspaces, workspace_members,
-- categories, payment_methods, subscriptions.
--
-- Conventions (development plan §5.3 + v1.1 supplement):
--   * UUID primary keys via gen_random_uuid() (built into PG 13+).
--   * TIMESTAMPTZ everywhere, stored UTC.
--   * NUMERIC(20,6) for money; ISO 4217 CHAR(3) currency.
--   * Every workspace-level table carries workspace_id.
--   * Composite unique keys (id, workspace_id) enable composite foreign
--     keys so a row can never reference another workspace's row.
--   * CHECK enums instead of loose VARCHARs.

CREATE TABLE users (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email         VARCHAR(320) NOT NULL,
    password_hash TEXT         NOT NULL,
    display_name  VARCHAR(100) NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ  NOT NULL DEFAULT now()
);

-- Email is stored lowercased by the application; the unique index is
-- case-insensitive as a belt-and-braces guarantee.
CREATE UNIQUE INDEX users_email_unique ON users (lower(email));

CREATE TABLE sessions (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      UUID        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    -- SHA-256 hex of the opaque session token; the raw token only ever
    -- lives in the user's cookie.
    token_hash   CHAR(64)    NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at   TIMESTAMPTZ NOT NULL,
    revoked_at   TIMESTAMPTZ,
    last_seen_at TIMESTAMPTZ,
    ip           INET,
    user_agent   VARCHAR(512)
);

CREATE UNIQUE INDEX sessions_token_hash_unique ON sessions (token_hash);
CREATE INDEX sessions_user_id_idx ON sessions (user_id);
CREATE INDEX sessions_expires_at_idx ON sessions (expires_at);

CREATE TABLE workspaces (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name         VARCHAR(100) NOT NULL,
    type         VARCHAR(20)  NOT NULL DEFAULT 'personal'
                 CHECK (type IN ('personal')),
    base_currency CHAR(3)     NOT NULL DEFAULT 'USD',
    timezone     VARCHAR(64)  NOT NULL DEFAULT 'UTC',
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ  NOT NULL DEFAULT now()
);

CREATE TABLE workspace_members (
    workspace_id UUID        NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    user_id      UUID        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role         VARCHAR(20) NOT NULL DEFAULT 'owner'
                 CHECK (role IN ('owner', 'admin', 'member')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, user_id)
);

CREATE INDEX workspace_members_user_id_idx ON workspace_members (user_id);

CREATE TABLE categories (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID        NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    name         VARCHAR(100) NOT NULL,
    icon         VARCHAR(100) NOT NULL DEFAULT '',
    color        VARCHAR(20)  NOT NULL DEFAULT '',
    sort_order   INTEGER      NOT NULL DEFAULT 0,
    is_system    BOOLEAN      NOT NULL DEFAULT false,
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ  NOT NULL DEFAULT now(),
    UNIQUE (id, workspace_id)
);

CREATE UNIQUE INDEX categories_workspace_name_unique
    ON categories (workspace_id, name);

CREATE TABLE payment_methods (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID        NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    name         VARCHAR(100) NOT NULL,
    description  VARCHAR(200) NOT NULL DEFAULT '',
    sort_order   INTEGER      NOT NULL DEFAULT 0,
    is_system    BOOLEAN      NOT NULL DEFAULT false,
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ  NOT NULL DEFAULT now(),
    UNIQUE (id, workspace_id)
);

CREATE UNIQUE INDEX payment_methods_workspace_name_unique
    ON payment_methods (workspace_id, name);

CREATE TABLE subscriptions (
    id                    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id          UUID        NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    name                  VARCHAR(200) NOT NULL,
    logo_url              VARCHAR(2048),
    website_url           VARCHAR(2048),
    management_url        VARCHAR(2048),
    description           TEXT        NOT NULL DEFAULT '',
    category_id           UUID,
    payment_method_id     UUID,
    amount                NUMERIC(20,6) NOT NULL CHECK (amount >= 0),
    currency              CHAR(3)     NOT NULL,
    billing_interval      INTEGER     NOT NULL CHECK (billing_interval > 0),
    billing_unit          VARCHAR(10) NOT NULL
                          CHECK (billing_unit IN ('day', 'week', 'month', 'year')),
    start_date            TIMESTAMPTZ NOT NULL,
    current_period_start  TIMESTAMPTZ,
    current_period_end    TIMESTAMPTZ,
    next_billing_date     TIMESTAMPTZ,
    trial_end             TIMESTAMPTZ,
    auto_renew            BOOLEAN     NOT NULL DEFAULT true,
    cancel_at_period_end  BOOLEAN     NOT NULL DEFAULT false,
    status                VARCHAR(20) NOT NULL DEFAULT 'active'
                          CHECK (status IN ('trial', 'active', 'paused', 'cancelled', 'expired')),
    notes                 TEXT        NOT NULL DEFAULT '',
    deleted_at            TIMESTAMPTZ,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (id, workspace_id),
    -- Composite FKs: a subscription may only reference categories and
    -- payment methods of ITS OWN workspace (plan §5.3).
    FOREIGN KEY (category_id, workspace_id)
        REFERENCES categories (id, workspace_id) ON DELETE SET NULL,
    FOREIGN KEY (payment_method_id, workspace_id)
        REFERENCES payment_methods (id, workspace_id) ON DELETE SET NULL
);

CREATE INDEX subscriptions_workspace_status_idx
    ON subscriptions (workspace_id, status)
    WHERE deleted_at IS NULL;
CREATE INDEX subscriptions_next_billing_idx
    ON subscriptions (workspace_id, next_billing_date)
    WHERE deleted_at IS NULL AND status IN ('trial', 'active');
