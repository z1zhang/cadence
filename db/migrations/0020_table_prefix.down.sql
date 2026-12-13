-- Revert the cadence_ table prefix (0020).

ALTER TABLE cadence_asset               RENAME TO asset;
ALTER TABLE cadence_icon_search_cache   RENAME TO icon_search_cache;
ALTER TABLE cadence_job_config          RENAME TO job_config;
ALTER TABLE cadence_feature_catalog     RENAME TO feature_catalog;
ALTER TABLE cadence_data_source         RENAME TO data_source;
ALTER TABLE cadence_exchange_rate       RENAME TO exchange_rate;
ALTER TABLE cadence_notification_log    RENAME TO notification_log;
ALTER TABLE cadence_reminder_rule       RENAME TO reminder_rule;
ALTER TABLE cadence_payment_record      RENAME TO payment_record;
ALTER TABLE cadence_subscription        RENAME TO subscription;
ALTER TABLE cadence_category            RENAME TO category;
ALTER TABLE cadence_workspace_currency  RENAME TO workspace_currency;
ALTER TABLE cadence_workspace_member    RENAME TO workspace_member;
ALTER TABLE cadence_workspace           RENAME TO workspace;
ALTER TABLE cadence_session             RENAME TO session;
ALTER TABLE cadence_user                RENAME TO "user";
