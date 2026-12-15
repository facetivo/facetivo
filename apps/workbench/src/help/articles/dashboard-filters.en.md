# Set up dashboard panel groups and filters

Use the controls below the group title to filter its data panels together. To hide a line temporarily, click its legend entry. Click again to restore it.

## Know where a filter applies

- A **group filter** applies before aggregation. A chart can use the selected order dates even if it does not show the date field.
- **Fixed group conditions** apply to every chart in the group. Choose saved conditions in group settings. A chart can also have its own fixed conditions. Clearing reader filters keeps both. If a metric requires a condition, select it by name. Entering the same comparison as a field filter cannot satisfy the requirement.
- The **legend** shows or hides values and series on one chart. On a bar chart of sales by category, click **Coffee** to hide that category. Click again to restore it. Group filters and other cards stay unchanged, and no query runs.

Each group uses one published dataset. Create separate groups for different datasets. Add standalone panels from the same dataset in group settings, or select several when creating a group. They inherit the group filters and fixed conditions.

For example, a received amount metric may require a paid order condition provided by its group. Moving the panel out of that group triggers a warning in the toolbar. Select the warning to open the panel and add the condition, or undo the move. Preview pauses for affected panels until their requirements are met. Resolve all warnings before saving or publishing the dashboard.

## Build a group with a date and channel filter

1. Edit a dashboard and select **Add to dashboard → New panel group**. Name it «Shipments» and choose a queryable shipment dataset. For this example, the dataset needs a filterable shipment date and a showable, filterable `channel` field.
2. From the group's header, use its plus button to add **Data panel**. The panel already has the group's dataset. Add one chart for shipment volume by day and another for shipment volume by channel. Apply each panel back to the dashboard.
3. On the right of the group header, open the funnel **Add filter**. Choose the shipment date in **Column**. Give the control a display name if needed and set a **Default** such as **Last 7 days**, then click **Apply**.
4. Use **Add filter** again and choose `channel`. Choose **Select values** to give readers a picker, then select the comparison. Click the new control, choose a channel, and select **Apply**. Both panels should now show shipments within that channel and date selection.
5. To fix one chart to a product family, [edit that panel](./dashboards) and select **Add condition** under **Fixed conditions**. Preview it while the group filters are set. It should count only rows that meet both the group choices and the panel condition.

Search text values across the entire column. Selected values stay checked when you search again. Apply the selection once you have all the values you want.

## Choose the range and days of the week

1. Open the group's date control. Select **Absolute** for a date, time or date and time range, depending on the field. A date range includes its final day.
2. For a moving window, select **Relative**. Use **Last…** to enter a number and unit, such as 45 days. **Previous week**, **Previous month**, **Previous quarter** and **Previous year** select complete calendar periods. **Week to date** and **Previous week** start on the day used by weekly charts for this field in this group. They use Monday when no chart specifies a week or when the charts use different start days.
3. On supported fields, choose **Day of week** to limit which rows count. For example, group the chart by week and set **Week starts on** to Saturday. Choose **Mon–Fri** in the group filter. Each week retains its Saturday label and counts only Monday through Friday.
4. Select **Apply**. A `+1` beside a range means a weekday selection also applies. Open the control to see the full selection.

While editing, save the current range or a relative rule as the default. **No default** keeps your current selection. To remove the selection, open the filter and choose **Clear**. Save the draft and publish. Opening the dashboard resolves a relative default at that time. A copied address keeps the dates and weekdays selected when you copied it.

## If a filter does not behave as expected

- **The field is unavailable.** The group offers supported fields the dataset marks as filterable. Pickers that list values also require the field to be showable. You can type a value for an eligible text field. Numeric comparisons and date ranges use the matching input types.
- **Several panels show no rows.** Clear one group control at a time to see which condition removes the matches. A date range includes its final day. A panel's fixed condition still applies when the group control is cleared.
- **Only one chart changes.** Check whether you clicked a legend entry. To refresh the whole group, use a control below the group title.
