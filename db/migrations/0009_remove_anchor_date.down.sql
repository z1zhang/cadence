ALTER TABLE cadence_subscription
    ADD COLUMN anchor_date timestamp with time zone;

UPDATE cadence_subscription SET anchor_date = start_date;

ALTER TABLE cadence_subscription
    ALTER COLUMN anchor_date SET NOT NULL;
