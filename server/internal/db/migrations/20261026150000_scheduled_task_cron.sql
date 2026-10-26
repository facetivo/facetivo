-- An empty expression keeps the existing weekday/hour/minute schedule.
-- Advanced schedules use five-field Cron in the task's IANA time zone.
ALTER TABLE scheduled_tasks
    ADD COLUMN cron_expression text NOT NULL DEFAULT '';
