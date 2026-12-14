# Set up dashboard panel groups and filters

Use the controls below the group title to filter its data panels together. To hide a line temporarily, click its legend entry. Click again to restore it.

## Know where a filter applies

- A **group filter** applies before aggregation. A chart can use the selected order dates even if it does not show the date field.
- **Fixed conditions** are part of a chart's query. An author can count paid orders only. Clearing the group filters keeps that condition in place.
- The **legend** shows or hides values and series on one chart. On a bar chart of sales by category, click **Coffee** to hide that category. Click again to restore it. Group filters and other cards stay unchanged, and no query runs.

Each group uses one published dataset. Create separate groups for different datasets. Move an independent panel into a group using its dataset to include it in that group's filters.

## Build a group with a date and channel filter

1. Edit a dashboard and select **Add to dashboard → New panel group**. Name it «Shipments» and choose a queryable shipment dataset. For this example, the dataset needs a filterable shipment date and a showable, filterable `channel` field.
2. From the group's header, use its plus button to add **Data panel**. The panel already has the group's dataset. Add one chart for shipment volume by day and another for shipment volume by channel. Apply each panel back to the dashboard.
3. On the right of the group header, open the funnel **Add filter**. Choose the shipment date in **Column**. Give the control a display name if needed and set a **Default** such as **Last 7 days**, then click **Apply**.
4. Use **Add filter** again and choose `channel`. Choose **Select values** to give readers a picker, then select the comparison. Click the new control, choose a channel, and select **Apply**. Both panels should now show shipments within that channel and date selection.
5. To fix one chart to a product family, [edit that panel](./dashboards) and use **Add panel filter**. Preview it while the group filters are set. It should count only rows that meet both the group choices and the panel condition.

An author can open a control's menu and choose **Use current value** to save the selection as the opening default, or clear the saved default. Save the draft and publish to ship the new filter configuration. When you copy the board's current address, the active group filter selections travel with the link.

## If a filter does not behave as expected

- **The field is unavailable.** The group offers supported fields the dataset marks as filterable. Pickers that list values also require the field to be showable. You can type a value for an eligible text field. Numeric comparisons and date ranges use the matching input types.
- **Several panels show no rows.** Clear one group control at a time to see which condition removes the matches. A date range includes its final day. A panel's fixed condition still applies when the group control is cleared.
- **Only one chart changes.** Check whether you clicked a legend entry. To refresh the whole group, use a control below the group title.
