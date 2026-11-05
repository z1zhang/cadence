-- Naming convention: singular table names.
--
-- "user" is a reserved word in PostgreSQL, so that one table (and every
-- reference to it) must stay double-quoted forever. Indexes,
-- constraints and FKs keep their names — only table names change.

ALTER TABLE users RENAME TO "user";
ALTER TABLE sessions RENAME TO session;
ALTER TABLE workspaces RENAME TO workspace;
ALTER TABLE workspace_members RENAME TO workspace_member;
ALTER TABLE categories RENAME TO category;
ALTER TABLE payment_methods RENAME TO payment_method;
ALTER TABLE subscriptions RENAME TO subscription;
ALTER TABLE payment_records RENAME TO payment_record;
ALTER TABLE workspace_currencies RENAME TO workspace_currency;
ALTER TABLE exchange_rates RENAME TO exchange_rate;
ALTER TABLE notification_logs RENAME TO notification_log;
ALTER TABLE reminder_rules RENAME TO reminder_rule;
