-- Data sources (exchange-rate and icon providers) plus the columns the
-- icon picker needs on subscriptions.
--
-- Exactly one enabled source per (workspace, kind) is enforced by a
-- partial unique index. Enabling is a two-statement transaction in the
-- repository; the index is the last line of defence against races.

CREATE TABLE data_source (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id         UUID        NOT NULL REFERENCES workspace (id) ON DELETE CASCADE,
    kind                 VARCHAR(32) NOT NULL
                         CHECK (kind IN ('exchange_rate', 'icon')),
    driver               VARCHAR(64) NOT NULL,
    name                 VARCHAR(200) NOT NULL,
    enabled              BOOLEAN     NOT NULL DEFAULT false,
    config               JSONB       NOT NULL DEFAULT '{}'::jsonb,
    encrypted_secret     TEXT,
    last_sync_at         TIMESTAMPTZ,
    last_success_at      TIMESTAMPTZ,
    last_sync_status     VARCHAR(16)
                         CHECK (last_sync_status IN ('running', 'success', 'failed')),
    last_sync_error      TEXT,
    last_sync_started_at TIMESTAMPTZ,
    sync_failures        INTEGER     NOT NULL DEFAULT 0,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, kind, name)
);

CREATE UNIQUE INDEX data_source_one_enabled_per_kind
    ON data_source (workspace_id, kind)
    WHERE enabled;

CREATE INDEX data_source_due_idx
    ON data_source (workspace_id, last_sync_at)
    WHERE enabled AND kind = 'exchange_rate';

-- Exchange-rate history: providers are now open-ended drivers, so the
-- old manual/frankfurter-only CHECK no longer applies. updated_at records
-- the last upsert of a given (workspace, base, quote, date) row.
ALTER TABLE exchange_rate DROP CONSTRAINT IF EXISTS exchange_rates_source_check;
ALTER TABLE exchange_rate ADD COLUMN updated_at TIMESTAMPTZ NOT NULL DEFAULT now();

-- Icon metadata stored alongside the existing logo_url.
ALTER TABLE subscription ADD COLUMN logo_provider VARCHAR(64);
ALTER TABLE subscription ADD COLUMN logo_slug VARCHAR(200);

-- Icon search cache. Keyed by driver too, so switching providers never
-- serves results cached from a different one.
CREATE TABLE icon_search_cache (
    workspace_id UUID        NOT NULL REFERENCES workspace (id) ON DELETE CASCADE,
    driver       VARCHAR(64) NOT NULL,
    query        VARCHAR(200) NOT NULL,
    results      JSONB       NOT NULL,
    expires_at   TIMESTAMPTZ NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, driver, query)
);

CREATE INDEX icon_search_cache_expires_idx
    ON icon_search_cache (expires_at);