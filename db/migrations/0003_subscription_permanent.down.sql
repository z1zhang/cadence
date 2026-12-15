ALTER TABLE cadence_subscription DROP CONSTRAINT IF EXISTS subscriptions_permanent_check;
ALTER TABLE cadence_subscription DROP COLUMN permanent;
