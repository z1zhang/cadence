-- Subscriptions track an explicit cycle anchor date. It equals
-- start_date at creation; a manual next-billing-date adjustment resets
-- it to the manually chosen day (development plan §4.3 v1.1). All
-- recurrence math derives occurrences from the anchor.

ALTER TABLE subscriptions ADD COLUMN anchor_date TIMESTAMPTZ;

-- Backfill for existing rows (none expected in v1, but stay idempotent).
UPDATE subscriptions SET anchor_date = start_date WHERE anchor_date IS NULL;

ALTER TABLE subscriptions ALTER COLUMN anchor_date SET NOT NULL;
