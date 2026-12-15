-- Roll back the single latest initialization migration.
SET search_path TO public;

DROP VIEW IF EXISTS "feature_catalog_summary";

DROP TABLE IF EXISTS "cadence_asset" CASCADE;
DROP TABLE IF EXISTS "cadence_data_source" CASCADE;
DROP TABLE IF EXISTS "cadence_dictionary_item" CASCADE;
DROP TABLE IF EXISTS "cadence_equipment" CASCADE;
DROP TABLE IF EXISTS "cadence_equipment_tag" CASCADE;
DROP TABLE IF EXISTS "cadence_exchange_rate" CASCADE;
DROP TABLE IF EXISTS "cadence_feature_catalog" CASCADE;
DROP TABLE IF EXISTS "cadence_icon_search_cache" CASCADE;
DROP TABLE IF EXISTS "cadence_job_config" CASCADE;
DROP TABLE IF EXISTS "cadence_notification_log" CASCADE;
DROP TABLE IF EXISTS "cadence_payment_record" CASCADE;
DROP TABLE IF EXISTS "cadence_reminder_rule" CASCADE;
DROP TABLE IF EXISTS "cadence_session" CASCADE;
DROP TABLE IF EXISTS "cadence_subscription" CASCADE;
DROP TABLE IF EXISTS "cadence_subscription_tag" CASCADE;
DROP TABLE IF EXISTS "cadence_user" CASCADE;
DROP TABLE IF EXISTS "cadence_workspace" CASCADE;
DROP TABLE IF EXISTS "cadence_workspace_currency" CASCADE;
DROP TABLE IF EXISTS "cadence_workspace_member" CASCADE;
