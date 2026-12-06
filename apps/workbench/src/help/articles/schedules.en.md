# Set up scheduled tasks

A schedule starts an Agent at a chosen time in the workspace that owns the trigger. Team managers can create and maintain schedules. Runs use the permissions of the account that configured the trigger.

## Choose the Agent and schedule

1. Open **Workspace tools → Integrations → Triggers** and select **Add trigger**. Choose the Agent from the current workspace and choose **Schedule** as the trigger type.
2. Set the time zone, for example **Asia/Shanghai**. Choose daily, specific weekdays, a day of the month, an exact date and time, or a five-field cron expression. Check **Schedule preview** before saving.
3. In **Agent input**, write what needs to happen. Insert the available `{{scheduledAt}}` variable if the Agent needs to know when the run was scheduled.
4. Save the trigger and enable it when ready.

## Decide whether to reuse context

Use a fresh conversation for independent work. Select **Continue this trigger’s conversation** when the next run needs the results of earlier runs. For example, instruct an Agent to note the latest warehouse partition it successfully analyzed, process any newer partitions on its next run, and report nothing when there are no new partitions. Keep the instruction explicit about when progress should advance.

## Test and verify

Open the saved trigger and select **Test trigger**. A test runs the Agent without sending messages externally. For a continuous schedule, the test uses a copy of the trigger’s conversation. Review the sample input and output in **Run history**, then look for the first actual run.

If a run is missing, check that the trigger is enabled and verify the next run in its time zone. A day such as the 31st is skipped in shorter months. For tool errors, check the configuring account's permissions. Personal OAuth tools are excluded from scheduled runs.

See [external tool authentication](./external-tools) for the credentials available to a scheduled run.
