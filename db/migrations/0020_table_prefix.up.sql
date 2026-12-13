-- 0020: every application table gets the cadence_ prefix (shared-DB
-- hygiene, and "user"/"session" stop being reserved-ish bare names).
--
-- Historical migrations keep creating the unprefixed names and this
-- migration renames them, so a fresh database ends up identical to an
-- upgraded one.

ALTER TABLE "user"                  RENAME TO cadence_user;
ALTER TABLE session                 RENAME TO cadence_session;
ALTER TABLE workspace               RENAME TO cadence_workspace;
ALTER TABLE workspace_member        RENAME TO cadence_workspace_member;
ALTER TABLE workspace_currency      RENAME TO cadence_workspace_currency;
ALTER TABLE category                RENAME TO cadence_category;
ALTER TABLE subscription            RENAME TO cadence_subscription;
ALTER TABLE payment_record          RENAME TO cadence_payment_record;
ALTER TABLE reminder_rule           RENAME TO cadence_reminder_rule;
ALTER TABLE notification_log        RENAME TO cadence_notification_log;
ALTER TABLE exchange_rate           RENAME TO cadence_exchange_rate;
ALTER TABLE data_source             RENAME TO cadence_data_source;
ALTER TABLE feature_catalog         RENAME TO cadence_feature_catalog;
ALTER TABLE job_config              RENAME TO cadence_job_config;
ALTER TABLE icon_search_cache       RENAME TO cadence_icon_search_cache;
ALTER TABLE asset                   RENAME TO cadence_asset;
