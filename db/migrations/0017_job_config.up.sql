-- Runtime configuration for the periodic jobs, so the schedule is
-- editable from the UI instead of requiring a restart with new env vars.
--
-- interval_seconds: how often the job loop wakes up.
-- daily_at: for jobs whose work is gated on a time of day (exchange sync),
-- the HH:MM (UTC) they may actually run; NULL means "every tick".
CREATE TABLE job_config (
    name             VARCHAR(50) PRIMARY KEY,
    interval_seconds INTEGER     NOT NULL CHECK (interval_seconds BETWEEN 10 AND 86400),
    daily_at         TIME,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO job_config (name, interval_seconds, daily_at)
VALUES ('reminders', 60, NULL),
       ('exchange-sync', 60, '00:00');
