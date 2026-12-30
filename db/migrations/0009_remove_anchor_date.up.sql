-- Future periods now continue from the current coverage end, so the separate
-- recurrence anchor is no longer stored or returned by the API.

ALTER TABLE cadence_subscription DROP COLUMN anchor_date;
