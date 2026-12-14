# Build and publish a dashboard

A dashboard puts charts, tables, and notes on one page. Build it manually, or open an Agent's draft in **Artifacts** and continue editing there. Save a draft while you work and publish it when readers should see the changes.

## Create a dashboard

1. On a desktop-width screen, choose the workspace where you want the dashboard and open **Artifacts → Dashboards**.
2. Select **New dashboard** from the directory's plus menu. To create a dashboard inside a folder, use **New dashboard** in that folder's own menu. Open the new board and give it a recognizable name.
3. Select the pencil icon **Edit** when the board is in reading mode. In **Add to dashboard**, choose **Data panel**, [Prometheus panel](./prometheus), **Text box**, or [New panel group](./dashboard-filters). A text box can explain what the page measures or when to use it.

In a team workspace open to everyone, any signed-in user can create dashboards, edit shared drafts, and publish. On a phone you can open dashboards and use their filters. Use a desktop-width screen for building and arranging panels.

## Build a shipment chart

1. Add a **Data panel** and select a queryable dataset. For this example, use a shipment dataset with `channel` published as a dimension. Each data panel uses one published dataset.
2. In the left fields pane, open the dimensions category. Use the plus next to `channel` or drag it into the rows area. Add **Row count** from the aggregatable category or a published shipment-count Measure to the number area. For monetary totals, use a published Measure or select an aggregation on a field published as aggregatable.
3. In the right **Chart** tab, choose a bar chart and check the preview. Try changing the grouping or ordering if it obscures the comparison. **Style** controls visual details. To add distinct series, use **Split by dimension** and choose another published dimension with a manageable number of values.
4. Name the panel “Shipments by channel” and select **Apply to draft**. To build a similar chart, duplicate the panel from its header and change the measure in the copy.

Open a field's details to read its type and allowed uses. Use its plus button or drag it into the panel to add it. Use the remove control on the selected field to take it out. Dataset rules determine whether a nested field can be used. Preview totals after expanding arrays because each element can contribute a row to the calculation.

## Arrange panels and compare periods

Drag the header to move a panel or its lower right corner to resize it. On a narrow canvas, choose **Arrange layout** first. With a card focused, use arrow keys to move it, Shift and an arrow key to resize it, or Shift + End for full width. Cards fill gaps within their own group. A wide card moves up when all its columns have room. Undoing a removal restores the previous layout.

Choose a time range, then open **Compare** in the chart editor. Compare with the same period last year, a previous period, or both. Set a lookback such as four weeks when the time grain allows it. For each measure, choose how to show the change or baseline and which direction counts as improvement. When comparison lines are visible, click their legend entries to hide or restore them.

## Save, share, and work with an Agent

**Apply to draft** keeps a panel in the board you're editing. Select **Save draft** to let collaborators continue your work. Select **Publish** to update the published version. Opening a published board shows that version first. Collaborators can open its shared draft to continue editing.

If your Agent has dashboard tools, ask for a specific layout and data source, then open the result in **Artifacts**. The Dashboards page and conversation use the same saved draft. Save your own changes before asking the Agent to extend them. Review the fields, filters, and results before publishing, then share the published address with people who have access to the data.

Use **Download dashboard as PNG** in the header for one image covering the entire scrollable area. It includes expanded groups, filter selections, visible series and the current page of each table. To share a single chart, use **Copy as image** in the card header while reading or previewing. Check what data is visible before sharing.

## Review and restore versions

On a published dashboard, open **Version history** and select a version to inspect its layout, text, and panel configuration. Once you've resolved any open drafts, **Restore this version** publishes that configuration as a new version. Dashboard panels query current data under the reader's access permissions. Existing dashboards start with the version published when history was enabled.

## Resolve common problems

- **A dataset or field is missing.** Check the board's workspace and the dataset's published field uses. A reader's current data access is checked when the panel runs.
- **A chart is empty or the chart type cannot use the chosen fields.** Preview with one dimension and one number first. Tables can be useful for checking what each row represents. Check the query's fixed conditions and any active panel-group filters.
- **A report needs a join.** Use Dataset SQL for the ad hoc analysis. For a recurring board, ask the data administrator for a published wide table or virtual dataset that contains the result.
- **Someone saved while you were editing.** Review the newer draft before continuing. Reapply changes you still need after the refresh. Publishing uses the current revision to protect other editors' work.
