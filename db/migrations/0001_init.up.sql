-- Cadence latest schema initialization.
-- Runs against an empty PostgreSQL database (13+).
-- The file is also the app's single bootstrap migration and can be
-- imported directly in 1Panel/psql; the schema_migrations marker at
-- the end lets the application's startup migrate step skip it.

SET search_path TO public;

CREATE TABLE "cadence_asset" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "workspace_id" uuid NOT NULL,
    "mime" character varying(100) NOT NULL,
    "size" integer NOT NULL,
    "width" integer DEFAULT 0 NOT NULL,
    "height" integer DEFAULT 0 NOT NULL,
    "bytes" bytea NOT NULL,
    "created_at" timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE "cadence_data_source" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "workspace_id" uuid NOT NULL,
    "kind" character varying(32) NOT NULL,
    "driver" character varying(64) NOT NULL,
    "name" character varying(200) NOT NULL,
    "enabled" boolean DEFAULT false NOT NULL,
    "config" jsonb DEFAULT '{}'::jsonb NOT NULL,
    "encrypted_secret" text,
    "last_sync_at" timestamp with time zone,
    "last_success_at" timestamp with time zone,
    "last_sync_status" character varying(16),
    "last_sync_error" text,
    "last_sync_started_at" timestamp with time zone,
    "sync_failures" integer DEFAULT 0 NOT NULL,
    "created_at" timestamp with time zone DEFAULT now() NOT NULL,
    "updated_at" timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE "cadence_dictionary_item" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "workspace_id" uuid NOT NULL,
    "name" character varying(160) NOT NULL,
    "icon" character varying(100) DEFAULT ''::character varying NOT NULL,
    "color" character varying(20) DEFAULT ''::character varying NOT NULL,
    "sort_order" integer DEFAULT 0 NOT NULL,
    "is_system" boolean DEFAULT false NOT NULL,
    "created_at" timestamp with time zone DEFAULT now() NOT NULL,
    "updated_at" timestamp with time zone DEFAULT now() NOT NULL,
    "parent_id" uuid,
    "kind" character varying(32) DEFAULT 'subscription'::character varying NOT NULL
);

CREATE TABLE "cadence_equipment" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "workspace_id" uuid NOT NULL,
    "name" character varying(200) NOT NULL,
    "model" character varying(120) DEFAULT ''::character varying NOT NULL,
    "image_url" text,
    "serial_number" character varying(120) DEFAULT ''::character varying NOT NULL,
    "purchase_date" timestamp with time zone NOT NULL,
    "purchase_price" numeric(20,6) NOT NULL,
    "currency" character(3) NOT NULL,
    "base_amount" numeric(20,6),
    "base_currency" character(3),
    "exchange_rate" numeric(20,10),
    "expected_lifespan_months" integer,
    "warranty_end" timestamp with time zone,
    "notes" text DEFAULT ''::text NOT NULL,
    "status" character varying(16) DEFAULT 'in_use'::character varying NOT NULL,
    "retired_at" timestamp with time zone,
    "resale_amount" numeric(20,6),
    "created_at" timestamp with time zone DEFAULT now() NOT NULL,
    "updated_at" timestamp with time zone DEFAULT now() NOT NULL,
    "category_id" uuid,
    "bundle_id" uuid,
    "brand_id" uuid,
    "purchase_channel_id" uuid
);

CREATE TABLE "cadence_equipment_tag" (
    "equipment_id" uuid NOT NULL,
    "tag_id" uuid NOT NULL,
    "workspace_id" uuid NOT NULL
);

CREATE TABLE "cadence_exchange_rate" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "workspace_id" uuid NOT NULL,
    "base_currency" character(3) NOT NULL,
    "quote_currency" character(3) NOT NULL,
    "rate" numeric(20,12) NOT NULL,
    "rate_date" date NOT NULL,
    "source" character varying(20) NOT NULL,
    "created_at" timestamp with time zone DEFAULT now() NOT NULL,
    "updated_at" timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE "cadence_feature_catalog" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "module" text NOT NULL,
    "feature" text NOT NULL,
    "summary" text DEFAULT ''::text NOT NULL,
    "api_endpoints" jsonb DEFAULT '[]'::jsonb NOT NULL,
    "endpoint_count" integer GENERATED ALWAYS AS (jsonb_array_length(api_endpoints)) STORED,
    "background_jobs" jsonb DEFAULT '[]'::jsonb NOT NULL,
    "notes" text DEFAULT ''::text NOT NULL,
    "sort_order" integer DEFAULT 0 NOT NULL,
    "created_at" timestamp with time zone DEFAULT now() NOT NULL,
    "updated_at" timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE "cadence_icon_search_cache" (
    "workspace_id" uuid NOT NULL,
    "driver" character varying(64) NOT NULL,
    "query" character varying(200) NOT NULL,
    "results" jsonb NOT NULL,
    "expires_at" timestamp with time zone NOT NULL,
    "created_at" timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE "cadence_job_config" (
    "name" character varying(50) NOT NULL,
    "interval_seconds" integer NOT NULL,
    "daily_at" time without time zone,
    "updated_at" timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE "cadence_notification_log" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "workspace_id" uuid NOT NULL,
    "subscription_id" uuid NOT NULL,
    "period_end" timestamp with time zone NOT NULL,
    "rule_offset_days" integer NOT NULL,
    "amount" numeric NOT NULL,
    "currency" character(3) NOT NULL,
    "created_at" timestamp with time zone DEFAULT now() NOT NULL,
    "read_at" timestamp with time zone
);

CREATE TABLE "cadence_payment_record" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "workspace_id" uuid NOT NULL,
    "subscription_id" uuid,
    "record_type" character varying(10) DEFAULT 'charge'::character varying NOT NULL,
    "parent_payment_id" uuid,
    "amount" numeric(20,6) NOT NULL,
    "currency" character(3) NOT NULL,
    "paid_at" timestamp with time zone NOT NULL,
    "transaction_id" character varying(255),
    "billing_period_start" timestamp with time zone,
    "billing_period_end" timestamp with time zone,
    "status" character varying(20) DEFAULT 'confirmed'::character varying NOT NULL,
    "notes" text DEFAULT ''::text NOT NULL,
    "base_amount" numeric(20,6),
    "base_currency" character(3),
    "exchange_rate" numeric(30,12),
    "voided_at" timestamp with time zone,
    "created_at" timestamp with time zone DEFAULT now() NOT NULL,
    "updated_at" timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE "cadence_reminder_rule" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "workspace_id" uuid NOT NULL,
    "offset_days" integer NOT NULL,
    "enabled" boolean DEFAULT true NOT NULL,
    "created_at" timestamp with time zone DEFAULT now() NOT NULL,
    "updated_at" timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE "cadence_session" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "user_id" uuid NOT NULL,
    "token_hash" character(64) NOT NULL,
    "created_at" timestamp with time zone DEFAULT now() NOT NULL,
    "expires_at" timestamp with time zone NOT NULL,
    "revoked_at" timestamp with time zone,
    "last_seen_at" timestamp with time zone,
    "ip" inet,
    "user_agent" character varying(512)
);

CREATE TABLE "cadence_subscription" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "workspace_id" uuid NOT NULL,
    "name" character varying(200) NOT NULL,
    "logo_url" character varying(2048),
    "website_url" character varying(2048),
    "management_url" character varying(2048),
    "description" text DEFAULT ''::text NOT NULL,
    "category_id" uuid,
    "amount" numeric(20,6) NOT NULL,
    "currency" character(3) NOT NULL,
    "billing_interval" integer NOT NULL,
    "billing_unit" character varying(10) NOT NULL,
    "start_date" timestamp with time zone NOT NULL,
    "current_period_start" timestamp with time zone,
    "current_period_end" timestamp with time zone,
    "next_billing_date" timestamp with time zone,
    "trial_end" timestamp with time zone,
    "auto_renew" boolean DEFAULT true NOT NULL,
    "cancel_at_period_end" boolean DEFAULT false NOT NULL,
    "status" character varying(20) DEFAULT 'active'::character varying NOT NULL,
    "notes" text DEFAULT ''::text NOT NULL,
    "deleted_at" timestamp with time zone,
    "created_at" timestamp with time zone DEFAULT now() NOT NULL,
    "updated_at" timestamp with time zone DEFAULT now() NOT NULL,
    "anchor_date" timestamp with time zone NOT NULL,
    "logo_provider" character varying(64),
    "logo_slug" character varying(200)
);

CREATE TABLE "cadence_subscription_tag" (
    "subscription_id" uuid NOT NULL,
    "tag_id" uuid NOT NULL,
    "workspace_id" uuid NOT NULL
);

CREATE TABLE "cadence_user" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "email" character varying(320) NOT NULL,
    "password_hash" text NOT NULL,
    "display_name" character varying(100) DEFAULT ''::character varying NOT NULL,
    "created_at" timestamp with time zone DEFAULT now() NOT NULL,
    "updated_at" timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE "cadence_workspace" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "name" character varying(100) NOT NULL,
    "type" character varying(20) DEFAULT 'personal'::character varying NOT NULL,
    "base_currency" character(3) DEFAULT 'USD'::bpchar NOT NULL,
    "timezone" character varying(64) DEFAULT 'UTC'::character varying NOT NULL,
    "created_at" timestamp with time zone DEFAULT now() NOT NULL,
    "updated_at" timestamp with time zone DEFAULT now() NOT NULL,
    "display_converted" boolean DEFAULT false NOT NULL
);

CREATE TABLE "cadence_workspace_currency" (
    "workspace_id" uuid NOT NULL,
    "code" character(3) NOT NULL,
    "created_at" timestamp with time zone DEFAULT now() NOT NULL,
    "updated_at" timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE "cadence_workspace_member" (
    "workspace_id" uuid NOT NULL,
    "user_id" uuid NOT NULL,
    "role" character varying(20) DEFAULT 'owner'::character varying NOT NULL,
    "created_at" timestamp with time zone DEFAULT now() NOT NULL
);

ALTER TABLE "cadence_asset" ADD CONSTRAINT "asset_pkey" PRIMARY KEY (id);

ALTER TABLE "cadence_data_source" ADD CONSTRAINT "data_source_pkey" PRIMARY KEY (id);
ALTER TABLE "cadence_data_source" ADD CONSTRAINT "data_source_workspace_id_kind_name_key" UNIQUE (workspace_id, kind, name);
ALTER TABLE "cadence_data_source" ADD CONSTRAINT "data_source_kind_check" CHECK (kind::text = ANY (ARRAY['exchange_rate'::character varying, 'icon'::character varying]::text[]));
ALTER TABLE "cadence_data_source" ADD CONSTRAINT "data_source_last_sync_status_check" CHECK (last_sync_status::text = ANY (ARRAY['running'::character varying, 'success'::character varying, 'failed'::character varying]::text[]));

ALTER TABLE "cadence_dictionary_item" ADD CONSTRAINT "categories_pkey" PRIMARY KEY (id);
ALTER TABLE "cadence_dictionary_item" ADD CONSTRAINT "categories_id_workspace_id_key" UNIQUE (id, workspace_id);
ALTER TABLE "cadence_dictionary_item" ADD CONSTRAINT "dictionary_kind_check" CHECK (kind::text = ANY (ARRAY['subscription_category'::character varying, 'equipment_category'::character varying, 'brand'::character varying, 'purchase_channel'::character varying, 'equipment_bundle'::character varying, 'tag'::character varying]::text[]));
ALTER TABLE "cadence_dictionary_item" ADD CONSTRAINT "dictionary_parent_kind_check" CHECK (parent_id IS NULL OR (kind::text = ANY (ARRAY['subscription_category'::character varying, 'equipment_category'::character varying]::text[])));
ALTER TABLE "cadence_dictionary_item" ADD CONSTRAINT "dictionary_parent_not_self" CHECK (parent_id IS NULL OR parent_id <> id);

ALTER TABLE "cadence_equipment" ADD CONSTRAINT "cadence_equipment_pkey" PRIMARY KEY (id);
ALTER TABLE "cadence_equipment" ADD CONSTRAINT "equipment_id_workspace_unique" UNIQUE (id, workspace_id);
ALTER TABLE "cadence_equipment" ADD CONSTRAINT "equipment_lifespan_check" CHECK (expected_lifespan_months IS NULL OR expected_lifespan_months > 0);
ALTER TABLE "cadence_equipment" ADD CONSTRAINT "equipment_price_check" CHECK (purchase_price >= 0::numeric);
ALTER TABLE "cadence_equipment" ADD CONSTRAINT "equipment_resale_check" CHECK (resale_amount IS NULL OR resale_amount >= 0::numeric);
ALTER TABLE "cadence_equipment" ADD CONSTRAINT "equipment_status_check" CHECK (status::text = ANY (ARRAY['in_use'::character varying, 'idle'::character varying, 'retired'::character varying, 'sold'::character varying, 'lost'::character varying]::text[]));

ALTER TABLE "cadence_equipment_tag" ADD CONSTRAINT "cadence_equipment_tag_pkey" PRIMARY KEY (equipment_id, tag_id);

ALTER TABLE "cadence_exchange_rate" ADD CONSTRAINT "exchange_rates_pkey" PRIMARY KEY (id);
ALTER TABLE "cadence_exchange_rate" ADD CONSTRAINT "exchange_rates_workspace_id_base_currency_quote_currency_ra_key" UNIQUE (workspace_id, base_currency, quote_currency, rate_date);
ALTER TABLE "cadence_exchange_rate" ADD CONSTRAINT "exchange_rates_rate_check" CHECK (rate > 0::numeric);

ALTER TABLE "cadence_feature_catalog" ADD CONSTRAINT "feature_catalog_pkey" PRIMARY KEY (id);
ALTER TABLE "cadence_feature_catalog" ADD CONSTRAINT "feature_catalog_module_feature_key" UNIQUE (module, feature);
ALTER TABLE "cadence_feature_catalog" ADD CONSTRAINT "feature_catalog_endpoints_is_array" CHECK (jsonb_typeof(api_endpoints) = 'array'::text);
ALTER TABLE "cadence_feature_catalog" ADD CONSTRAINT "feature_catalog_jobs_is_array" CHECK (jsonb_typeof(background_jobs) = 'array'::text);

ALTER TABLE "cadence_icon_search_cache" ADD CONSTRAINT "icon_search_cache_pkey" PRIMARY KEY (workspace_id, driver, query);

ALTER TABLE "cadence_job_config" ADD CONSTRAINT "job_config_pkey" PRIMARY KEY (name);
ALTER TABLE "cadence_job_config" ADD CONSTRAINT "job_config_interval_seconds_check" CHECK (interval_seconds >= 10 AND interval_seconds <= 86400);

ALTER TABLE "cadence_notification_log" ADD CONSTRAINT "notification_logs_pkey" PRIMARY KEY (id);
ALTER TABLE "cadence_notification_log" ADD CONSTRAINT "notification_logs_workspace_id_subscription_id_period_end_r_key" UNIQUE (workspace_id, subscription_id, period_end, rule_offset_days);

ALTER TABLE "cadence_payment_record" ADD CONSTRAINT "payment_records_pkey" PRIMARY KEY (id);
ALTER TABLE "cadence_payment_record" ADD CONSTRAINT "payment_records_id_workspace_id_key" UNIQUE (id, workspace_id);
ALTER TABLE "cadence_payment_record" ADD CONSTRAINT "payment_records_amount_check" CHECK (amount > 0::numeric);
ALTER TABLE "cadence_payment_record" ADD CONSTRAINT "payment_records_check" CHECK (record_type::text = 'charge'::text OR parent_payment_id IS NOT NULL);
ALTER TABLE "cadence_payment_record" ADD CONSTRAINT "payment_records_check1" CHECK (status::text = 'confirmed'::text OR voided_at IS NOT NULL);
ALTER TABLE "cadence_payment_record" ADD CONSTRAINT "payment_records_record_type_check" CHECK (record_type::text = ANY (ARRAY['charge'::character varying, 'refund'::character varying]::text[]));
ALTER TABLE "cadence_payment_record" ADD CONSTRAINT "payment_records_status_check" CHECK (status::text = ANY (ARRAY['confirmed'::character varying, 'voided'::character varying]::text[]));

ALTER TABLE "cadence_reminder_rule" ADD CONSTRAINT "reminder_rules_pkey" PRIMARY KEY (id);
ALTER TABLE "cadence_reminder_rule" ADD CONSTRAINT "reminder_rules_workspace_id_offset_days_key" UNIQUE (workspace_id, offset_days);
ALTER TABLE "cadence_reminder_rule" ADD CONSTRAINT "reminder_rules_offset_days_check" CHECK (offset_days >= 0 AND offset_days <= 60);

ALTER TABLE "cadence_session" ADD CONSTRAINT "sessions_pkey" PRIMARY KEY (id);

ALTER TABLE "cadence_subscription" ADD CONSTRAINT "subscriptions_pkey" PRIMARY KEY (id);
ALTER TABLE "cadence_subscription" ADD CONSTRAINT "subscriptions_id_workspace_id_key" UNIQUE (id, workspace_id);
ALTER TABLE "cadence_subscription" ADD CONSTRAINT "subscriptions_amount_check" CHECK (amount >= 0::numeric);
ALTER TABLE "cadence_subscription" ADD CONSTRAINT "subscriptions_billing_interval_check" CHECK (billing_interval > 0);
ALTER TABLE "cadence_subscription" ADD CONSTRAINT "subscriptions_billing_unit_check" CHECK (billing_unit::text = ANY (ARRAY['day'::character varying, 'week'::character varying, 'month'::character varying, 'year'::character varying]::text[]));
ALTER TABLE "cadence_subscription" ADD CONSTRAINT "subscriptions_status_check" CHECK (status::text = ANY (ARRAY['trial'::character varying, 'active'::character varying, 'paused'::character varying, 'cancelled'::character varying, 'expired'::character varying]::text[]));

ALTER TABLE "cadence_subscription_tag" ADD CONSTRAINT "cadence_subscription_tag_pkey" PRIMARY KEY (subscription_id, tag_id);

ALTER TABLE "cadence_user" ADD CONSTRAINT "users_pkey" PRIMARY KEY (id);

ALTER TABLE "cadence_workspace" ADD CONSTRAINT "workspaces_pkey" PRIMARY KEY (id);
ALTER TABLE "cadence_workspace" ADD CONSTRAINT "workspaces_type_check" CHECK (type::text = 'personal'::text);

ALTER TABLE "cadence_workspace_currency" ADD CONSTRAINT "workspace_currencies_pkey" PRIMARY KEY (workspace_id, code);
ALTER TABLE "cadence_workspace_currency" ADD CONSTRAINT "workspace_currencies_code_check" CHECK (code ~ '^[A-Z]{3}$'::text);

ALTER TABLE "cadence_workspace_member" ADD CONSTRAINT "workspace_members_pkey" PRIMARY KEY (workspace_id, user_id);
ALTER TABLE "cadence_workspace_member" ADD CONSTRAINT "workspace_members_role_check" CHECK (role::text = ANY (ARRAY['owner'::character varying, 'admin'::character varying, 'member'::character varying]::text[]));

CREATE INDEX asset_workspace_idx ON public.cadence_asset USING btree (workspace_id);
CREATE INDEX cadence_equipment_brand_idx ON public.cadence_equipment USING btree (brand_id);
CREATE INDEX cadence_equipment_bundle_idx ON public.cadence_equipment USING btree (bundle_id);
CREATE INDEX cadence_equipment_category_idx ON public.cadence_equipment USING btree (category_id);
CREATE INDEX cadence_equipment_purchase_channel_idx ON public.cadence_equipment USING btree (purchase_channel_id);
CREATE INDEX cadence_equipment_status_idx ON public.cadence_equipment USING btree (workspace_id, status);
CREATE INDEX cadence_equipment_tag_tag_idx ON public.cadence_equipment_tag USING btree (tag_id, workspace_id);
CREATE INDEX cadence_equipment_workspace_idx ON public.cadence_equipment USING btree (workspace_id);
CREATE INDEX cadence_subscription_tag_tag_idx ON public.cadence_subscription_tag USING btree (tag_id, workspace_id);
CREATE INDEX data_source_due_idx ON public.cadence_data_source USING btree (workspace_id, last_sync_at) WHERE (enabled AND ((kind)::text = 'exchange_rate'::text));
CREATE INDEX dictionary_kind_idx ON public.cadence_dictionary_item USING btree (workspace_id, kind);
CREATE INDEX dictionary_parent_idx ON public.cadence_dictionary_item USING btree (workspace_id, parent_id);
CREATE INDEX feature_catalog_module_idx ON public.cadence_feature_catalog USING btree (module, sort_order);
CREATE INDEX icon_search_cache_expires_idx ON public.cadence_icon_search_cache USING btree (expires_at);
CREATE INDEX idx_exchange_rates_lookup ON public.cadence_exchange_rate USING btree (workspace_id, base_currency, quote_currency, rate_date DESC);
CREATE INDEX idx_notification_logs_subscription ON public.cadence_notification_log USING btree (subscription_id);
CREATE INDEX idx_notification_logs_workspace_read ON public.cadence_notification_log USING btree (workspace_id, created_at DESC);
CREATE INDEX payments_parent_idx ON public.cadence_payment_record USING btree (parent_payment_id) WHERE ((status)::text = 'confirmed'::text);
CREATE INDEX payments_workspace_paid_at_idx ON public.cadence_payment_record USING btree (workspace_id, paid_at) WHERE ((status)::text = 'confirmed'::text);
CREATE INDEX payments_workspace_subscription_idx ON public.cadence_payment_record USING btree (workspace_id, subscription_id) WHERE ((status)::text = 'confirmed'::text);
CREATE INDEX sessions_expires_at_idx ON public.cadence_session USING btree (expires_at);
CREATE INDEX sessions_user_id_idx ON public.cadence_session USING btree (user_id);
CREATE INDEX subscriptions_next_billing_idx ON public.cadence_subscription USING btree (workspace_id, next_billing_date) WHERE ((deleted_at IS NULL) AND ((status)::text = ANY ((ARRAY['trial'::character varying, 'active'::character varying])::text[])));
CREATE INDEX subscriptions_workspace_status_idx ON public.cadence_subscription USING btree (workspace_id, status) WHERE (deleted_at IS NULL);
CREATE INDEX workspace_members_user_id_idx ON public.cadence_workspace_member USING btree (user_id);
CREATE UNIQUE INDEX data_source_one_enabled_per_kind ON public.cadence_data_source USING btree (workspace_id, kind) WHERE enabled;
CREATE UNIQUE INDEX dictionary_workspace_kind_name_unique ON public.cadence_dictionary_item USING btree (workspace_id, kind, name);
CREATE UNIQUE INDEX sessions_token_hash_unique ON public.cadence_session USING btree (token_hash);
CREATE UNIQUE INDEX users_email_unique ON public.cadence_user USING btree (lower((email)::text));

ALTER TABLE "cadence_asset" ADD CONSTRAINT "asset_workspace_id_fkey" FOREIGN KEY (workspace_id) REFERENCES cadence_workspace(id) ON DELETE CASCADE;
ALTER TABLE "cadence_data_source" ADD CONSTRAINT "data_source_workspace_id_fkey" FOREIGN KEY (workspace_id) REFERENCES cadence_workspace(id) ON DELETE CASCADE;
ALTER TABLE "cadence_dictionary_item" ADD CONSTRAINT "categories_workspace_id_fkey" FOREIGN KEY (workspace_id) REFERENCES cadence_workspace(id) ON DELETE CASCADE;
ALTER TABLE "cadence_dictionary_item" ADD CONSTRAINT "dictionary_parent_workspace_fkey" FOREIGN KEY (parent_id, workspace_id) REFERENCES cadence_dictionary_item(id, workspace_id) ON DELETE SET NULL (parent_id);
ALTER TABLE "cadence_equipment" ADD CONSTRAINT "cadence_equipment_workspace_id_fkey" FOREIGN KEY (workspace_id) REFERENCES cadence_workspace(id) ON DELETE CASCADE;
ALTER TABLE "cadence_equipment" ADD CONSTRAINT "equipment_brand_workspace_fkey" FOREIGN KEY (brand_id, workspace_id) REFERENCES cadence_dictionary_item(id, workspace_id) ON DELETE SET NULL (brand_id);
ALTER TABLE "cadence_equipment" ADD CONSTRAINT "equipment_bundle_workspace_fkey" FOREIGN KEY (bundle_id, workspace_id) REFERENCES cadence_dictionary_item(id, workspace_id) ON DELETE SET NULL (bundle_id);
ALTER TABLE "cadence_equipment" ADD CONSTRAINT "equipment_category_workspace_fkey" FOREIGN KEY (category_id, workspace_id) REFERENCES cadence_dictionary_item(id, workspace_id) ON DELETE SET NULL (category_id);
ALTER TABLE "cadence_equipment" ADD CONSTRAINT "equipment_purchase_channel_workspace_fkey" FOREIGN KEY (purchase_channel_id, workspace_id) REFERENCES cadence_dictionary_item(id, workspace_id) ON DELETE SET NULL (purchase_channel_id);
ALTER TABLE "cadence_equipment_tag" ADD CONSTRAINT "equipment_tag_equipment_workspace_fkey" FOREIGN KEY (equipment_id, workspace_id) REFERENCES cadence_equipment(id, workspace_id) ON DELETE CASCADE;
ALTER TABLE "cadence_equipment_tag" ADD CONSTRAINT "equipment_tag_tag_workspace_fkey" FOREIGN KEY (tag_id, workspace_id) REFERENCES cadence_dictionary_item(id, workspace_id) ON DELETE CASCADE;
ALTER TABLE "cadence_exchange_rate" ADD CONSTRAINT "exchange_rates_workspace_id_fkey" FOREIGN KEY (workspace_id) REFERENCES cadence_workspace(id) ON DELETE CASCADE;
ALTER TABLE "cadence_icon_search_cache" ADD CONSTRAINT "icon_search_cache_workspace_id_fkey" FOREIGN KEY (workspace_id) REFERENCES cadence_workspace(id) ON DELETE CASCADE;
ALTER TABLE "cadence_notification_log" ADD CONSTRAINT "notification_logs_subscription_id_fkey" FOREIGN KEY (subscription_id) REFERENCES cadence_subscription(id) ON DELETE CASCADE;
ALTER TABLE "cadence_notification_log" ADD CONSTRAINT "notification_logs_workspace_id_fkey" FOREIGN KEY (workspace_id) REFERENCES cadence_workspace(id) ON DELETE CASCADE;
ALTER TABLE "cadence_payment_record" ADD CONSTRAINT "payment_records_parent_payment_id_workspace_id_fkey" FOREIGN KEY (parent_payment_id, workspace_id) REFERENCES cadence_payment_record(id, workspace_id) ON DELETE RESTRICT;
ALTER TABLE "cadence_payment_record" ADD CONSTRAINT "payment_records_subscription_id_workspace_id_fkey" FOREIGN KEY (subscription_id, workspace_id) REFERENCES cadence_subscription(id, workspace_id) ON DELETE RESTRICT;
ALTER TABLE "cadence_payment_record" ADD CONSTRAINT "payment_records_workspace_id_fkey" FOREIGN KEY (workspace_id) REFERENCES cadence_workspace(id) ON DELETE CASCADE;
ALTER TABLE "cadence_reminder_rule" ADD CONSTRAINT "reminder_rules_workspace_id_fkey" FOREIGN KEY (workspace_id) REFERENCES cadence_workspace(id) ON DELETE CASCADE;
ALTER TABLE "cadence_session" ADD CONSTRAINT "sessions_user_id_fkey" FOREIGN KEY (user_id) REFERENCES cadence_user(id) ON DELETE CASCADE;
ALTER TABLE "cadence_subscription" ADD CONSTRAINT "subscription_category_workspace_fkey" FOREIGN KEY (category_id, workspace_id) REFERENCES cadence_dictionary_item(id, workspace_id) ON DELETE SET NULL (category_id);
ALTER TABLE "cadence_subscription" ADD CONSTRAINT "subscriptions_workspace_id_fkey" FOREIGN KEY (workspace_id) REFERENCES cadence_workspace(id) ON DELETE CASCADE;
ALTER TABLE "cadence_subscription_tag" ADD CONSTRAINT "subscription_tag_subscription_workspace_fkey" FOREIGN KEY (subscription_id, workspace_id) REFERENCES cadence_subscription(id, workspace_id) ON DELETE CASCADE;
ALTER TABLE "cadence_subscription_tag" ADD CONSTRAINT "subscription_tag_tag_workspace_fkey" FOREIGN KEY (tag_id, workspace_id) REFERENCES cadence_dictionary_item(id, workspace_id) ON DELETE CASCADE;
ALTER TABLE "cadence_workspace_currency" ADD CONSTRAINT "workspace_currencies_workspace_id_fkey" FOREIGN KEY (workspace_id) REFERENCES cadence_workspace(id) ON DELETE CASCADE;
ALTER TABLE "cadence_workspace_member" ADD CONSTRAINT "workspace_members_user_id_fkey" FOREIGN KEY (user_id) REFERENCES cadence_user(id) ON DELETE CASCADE;
ALTER TABLE "cadence_workspace_member" ADD CONSTRAINT "workspace_members_workspace_id_fkey" FOREIGN KEY (workspace_id) REFERENCES cadence_workspace(id) ON DELETE CASCADE;

CREATE VIEW "feature_catalog_summary" AS
SELECT module,
    count(*) AS features,
    sum(endpoint_count) AS endpoints,
    count(*) FILTER (WHERE jsonb_array_length(background_jobs) > 0) AS features_with_jobs
   FROM cadence_feature_catalog
  GROUP BY module
  ORDER BY (sum(endpoint_count)) DESC, module;

-- Static seed data.
INSERT INTO cadence_feature_catalog (module, feature, summary, api_endpoints, background_jobs, notes, sort_order) VALUES ('identity', '账号与会话', '注册、登录、登出、会话查询、改密码', '["POST /auth/register", "POST /auth/login", "POST /auth/logout", "GET /auth/session", "POST /auth/change-password"]'::jsonb, '[]'::jsonb, '改密码会吊销其它会话；登录有按 IP 的限流。', 10);
INSERT INTO cadence_feature_catalog (module, feature, summary, api_endpoints, background_jobs, notes, sort_order) VALUES ('workspace', '工作区信息', '读取与修改当前工作区（名称、基础币种、时区、显示换算开关）', '["GET /workspaces/current", "PATCH /workspaces/current"]'::jsonb, '[]'::jsonb, '个人版只有 personal 类型，没有多工作区切换端点。', 20);
INSERT INTO cadence_feature_catalog (module, feature, summary, api_endpoints, background_jobs, notes, sort_order) VALUES ('category', '分类管理', '分类的增删改查，含系统预置分类', '["GET /categories", "POST /categories", "PATCH /categories/{id}", "DELETE /categories/{id}"]'::jsonb, '[]'::jsonb, '没有单条 GET；系统分类与自定义分类共用同一套端点。', 30);
INSERT INTO cadence_feature_catalog (module, feature, summary, api_endpoints, background_jobs, notes, sort_order) VALUES ('subscription', '订阅增删改查', '订阅列表（筛选/搜索/排序/分页）、创建、详情、修改、删除', '["GET /subscriptions", "POST /subscriptions", "GET /subscriptions/{id}", "PATCH /subscriptions/{id}", "DELETE /subscriptions/{id}"]'::jsonb, '[]'::jsonb, '删除是软删除；列表筛选与搜索在服务端。', 50);
INSERT INTO cadence_feature_catalog (module, feature, summary, api_endpoints, background_jobs, notes, sort_order) VALUES ('subscription', '订阅状态机', '暂停/恢复、取消/撤销取消、归档/恢复、手动续费', '["POST /subscriptions/{id}/pause", "POST /subscriptions/{id}/resume", "POST /subscriptions/{id}/cancel", "POST /subscriptions/{id}/uncancel", "POST /subscriptions/{id}/archive", "POST /subscriptions/{id}/restore", "POST /subscriptions/{id}/renew"]'::jsonb, '["reminder-worker"]'::jsonb, '7 个动作端点共享一个状态机；worker 也会改状态（到期 expired、自动推进周期）。', 60);
INSERT INTO cadence_feature_catalog (module, feature, summary, api_endpoints, background_jobs, notes, sort_order) VALUES ('payment', '记账与退款', '记账、退款、作废、元数据修改、列表与详情', '["GET /payments", "POST /payments", "POST /payments/refunds", "GET /payments/{id}", "PATCH /payments/{id}", "DELETE /payments/{id}"]'::jsonb, '[]'::jsonb, '金额/币种/付款日不可变；DELETE 语义是作废而不是删除。', 70);
INSERT INTO cadence_feature_catalog (module, feature, summary, api_endpoints, background_jobs, notes, sort_order) VALUES ('currency', '币种与汇率', '配置币种、手动录入带日期的汇率、查询最新/指定日期汇率', '["GET /currencies", "POST /currencies", "DELETE /currencies/{code}", "GET /exchange-rates", "GET /exchange-rates/rate", "POST /exchange-rates"]'::jsonb, '["exchange-scheduler"]'::jsonb, '汇率有手动录入与外部同步两条写入路径，同一 (base,quote,date) 只增不改。', 80);
INSERT INTO cadence_feature_catalog (module, feature, summary, api_endpoints, background_jobs, notes, sort_order) VALUES ('datasource', '数据源管理', '第三方驱动目录、增删改查、连接测试、启停、手动同步', '["GET /data-sources", "GET /data-sources/providers", "POST /data-sources", "GET /data-sources/{id}", "PATCH /data-sources/{id}", "DELETE /data-sources/{id}", "POST /data-sources/{id}/test", "POST /data-sources/{id}/enable", "POST /data-sources/{id}/disable", "POST /data-sources/{id}/sync"]'::jsonb, '["exchange-scheduler"]'::jsonb, '端点最多的模块（10 个）；同类数据源同时只允许启用一个，凭据加密存储。', 90);
INSERT INTO cadence_feature_catalog (module, feature, summary, api_endpoints, background_jobs, notes, sort_order) VALUES ('datasource', '图标搜索', '经启用的图标源搜索图标，结果按工作区+驱动+关键字缓存', '["GET /icons/search"]'::jsonb, '[]'::jsonb, '没有独立的图标写操作，结果只用于订阅 logo。', 100);
INSERT INTO cadence_feature_catalog (module, feature, summary, api_endpoints, background_jobs, notes, sort_order) VALUES ('notification', '站内通知', '通知列表、标记单条已读、全部已读', '["GET /notifications", "POST /notifications/read-all", "POST /notifications/{id}/read"]'::jsonb, '["reminder-worker"]'::jsonb, '通知只由 worker 生成，没有创建端点。', 110);
INSERT INTO cadence_feature_catalog (module, feature, summary, api_endpoints, background_jobs, notes, sort_order) VALUES ('notification', '提醒规则', '每个工作区 4 条默认规则（30/7/1/0 天），可单独启用/停用', '["GET /reminder-rules", "PATCH /reminder-rules/{id}"]'::jsonb, '["reminder-worker"]'::jsonb, '只能改 enabled，不能增删规则或改天数。', 120);
INSERT INTO cadence_feature_catalog (module, feature, summary, api_endpoints, background_jobs, notes, sort_order) VALUES ('importexport', '导入导出', '整工作区 JSON 导出；导入支持先预览再应用', '["GET /import-export/export", "POST /import-export/import"]'::jsonb, '[]'::jsonb, '只有 JSON，没有 CSV；导入在单事务内执行。', 130);
INSERT INTO cadence_feature_catalog (module, feature, summary, api_endpoints, background_jobs, notes, sort_order) VALUES ('analytics', '仪表盘统计', '实际支出、预测、分类/币种分布、即将到期计数', '["GET /analytics/overview"]'::jsonb, '["reminder-worker"]'::jsonb, '一个端点承担全部图表数据；Actual 与 Forecast 物理隔离。', 140);
INSERT INTO cadence_job_config (name, interval_seconds, daily_at) VALUES ('exchange-sync', 60, '00:00:00');
INSERT INTO cadence_job_config (name, interval_seconds, daily_at) VALUES ('reminders', 60, NULL);

-- Mark the schema as the single migration version. This makes the same
-- file safe both for direct import and for the image's startup migrate.
CREATE TABLE IF NOT EXISTS public.schema_migrations (
    version BIGINT  NOT NULL PRIMARY KEY,
    dirty   BOOLEAN NOT NULL
);
INSERT INTO public.schema_migrations (version, dirty) VALUES (1, false)
ON CONFLICT (version) DO NOTHING;
