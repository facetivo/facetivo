-- Cron is optional: an empty expression keeps the weekday wall-clock schedule.
ALTER TABLE scheduled_tasks
    ADD COLUMN IF NOT EXISTS cron_expression text NOT NULL DEFAULT '';
