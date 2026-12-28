# Dashboards

A dashboard arranges charts and text panels in a workspace. Everyone who can enter the team
workspace can create dashboards and folders, edit shared drafts, and publish. This includes all
signed-in users when the workspace is open to everyone. The dashboard creator and workspace creator
can delete a dashboard.

Editing opens a shared draft, which collaborators can continue in another tab or in a conversation's
Artifacts. A published dashboard opens on its published version and shows when there is a shared
draft. The server checks both the draft revision and the published version it is based on to prevent
one collaborator from overwriting another.

## Working with an Agent

Ask the Agent to build a dashboard, then open its tool result in Artifacts. The editor there uses the
same dashboard and draft as the Dashboards page. Save human changes to the draft before asking the
Agent to build on them. With a dashboard open, a message identifies the active dashboard so you can
ask for changes to it directly. Review the result and publish it from the editor when ready.

`dashboard_create` can populate a new draft with charts, text, panel groups and
filters. `dashboard_read` returns the shared draft for an editor when available,
or the published board otherwise. Choose the smallest read that answers the question.

| Selector alongside `dashboardId` | Content |
| --- | --- |
| `overview: true` | `panelIndex` and `sectionIndex` with IDs, titles, chart kinds and group references. Text panels without a title include a short preview. |
| `panelTitle: "Regional sales"` | The complete definition of the one panel with this exact title in any language. If the title matches zero or multiple panels, check the overview and use IDs. |
| `panelIds: ["sales"]` | Complete definitions for those panels. |
| `sectionIds: ["weekly"]` | Group definitions including filters. Request member panels explicitly with `panelIds` in the same call if needed. |
| `full: true` | Complete board. |
| No selector | Native chat defaults to the overview above eight panels or eight groups. Unqualified MCP reads retain the full board. |

Use either `panelTitle` or `panelIds` in one request. Both can include
`sectionIds`. Selected results and overviews have `partial: true`. Unknown or repeated IDs
fail the read. Use the latest read or successful save to set `expectedVersion`
from `version` and pass `baseVersion` unchanged. A conflict requires a fresh read.

For example, a `dashboard_update` can rename a chart and set the precision on
the same draft without sending its query or the other panels.

```json
{
  "dashboardId": "80bce334-8f34-4e1a-a779-b0617026024d",
  "expectedVersion": 7,
  "baseVersion": 3,
  "panelPatches": [
    { "id": "sales", "title": { "zh": "本周销售额" }, "format": { "decimals": 2 } }
  ]
}
```

`panelPatches` accepts `title`, `x`, `y`, `w`, `h`, `viz`, `format` and `labels`.
Nested objects merge by key, arrays and scalars replace the value, and `null`
removes a nested key. For a translated title, supply the changed language tags.
`sectionPatches` accepts `title`, `collapsed` and `y`. All edits are validated
together. An ID may appear in only one operation per collection.

Use `panels` and `sections` to add entries or supply complete replacements by ID,
including changes to queries or data sources. Use `removePanelIds` and
`removeSectionIds` for explicit removals. Chart definitions still use the
structured single-dataset query or a configured Prometheus connection.

## Panels and groups

| Part | Meaning |
| --- | --- |
| `body.grid` | The columns, row height and spacing used to lay out panels. |
| `body.panels` | Panel placement, structured query and visual settings. |
| `body.sections` | Panel groups with a title, one published dataset slug and optional filters. |
| `body.theme` | The board's chart palette. |

A standalone data panel selects one published dataset. A grouped panel stores the group ID in
`section` and inherits its dataset and group filters. Each data panel can define fixed conditions,
select fields and measures, and set grouping, ordering and row limits. Text panels carry text and
presentation settings.

Use Dataset SQL for ad hoc joins, CTEs and other multi-source analysis. When the result belongs in
a recurring dashboard, use a prepared warehouse table or an admin-published virtual dataset.
Dashboard authors use either through its published fields and measures.

## Group filters

Authors choose filter fields from the group's dataset. A group can offer date ranges, numbers,
text inputs and value pickers according to the dataset declaration. Value pickers use fields with
both display and filter permissions. Each data panel in the group applies the same conditions
before aggregation, including charts that omit the filter field from their output. A panel's fixed
conditions combine with the group filters using AND and remain in effect for period comparisons.

Selected values live in the dashboard URL, such as `?f.channel1=direct`. A shared URL preserves the
current selection. Authors can save a selected value as the default. Relative date defaults, such as
`last7d`, become concrete dates when the board opens. The presets `previousWeek`,
`previousMonth`, `previousQuarter` and `previousYear` select complete calendar periods.
`wtd`, `mtd`, `qtd` and `ytd` include today. Weekly presets follow the weekly bucket
for the same field in this group, falling back to Monday for mixed calendars. A date range includes its last date by using the next day as an exclusive upper bound.

## Data definitions

The field catalog shows localized names of data definitions available in the dashboard's workspace.
A metric can occupy a chart's measure slot, and a filter definition acts as a fixed condition on the
chart. A dashboard saves the selected definition's stable name. Each panel run expands the current
definition and checks the fields and operations against the current dataset declaration.
A metric requirement checks named conditions in the panel's `question.definitionFilters` and its
group's `definitionFilters`. Each reference is an object such as `{"name":"paid_only"}`.
The effective query combines these conditions with AND and uses each name once. Group references
remain on the group. Moving a panel out of the group removes those inherited conditions. A reader's
filter values and equivalent field comparisons cannot establish a required reference. Validation
runs on draft save, publication and execution. Adding a condition explicitly affects all metrics
in the query or group. See [metric requirements](./datasets.md#conditions-required-by-a-workspace-metric).

## Execution and access

`POST /api/workbench/panels/ask` executes a structured question against its selected dataset.
`POST /api/workbench/panels/compare` uses the same model for period comparisons. Both accept
resolved group conditions alongside the fixed filters on each panel query and run through the Dataset compiler.
When an API client supplies a structured `where` expression, the same reference checks apply
to its AND, OR and NOT branches as in Dataset SQL. Saved boards use named metrics as
whole measure slots and combine the group's and panel's named filters with AND.
Executions check the reader's
dataset access in the dashboard workspace and the declared permissions of the fields they use.
The dashboard body stores definitions and layout. Query results follow the Dataset answer cache.

Documents and Agent responses can render their SQL charts through the Dataset query APIs and the
generic SQL comparison endpoint.
