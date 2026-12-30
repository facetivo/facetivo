# Workbench UI

A Workbench URL identifies the current space and resource. The shell owns space switching, conversation search within that space, appearance controls, the account menu and primary navigation. Each route owns its data and its page commands. The same components render personal and group spaces.

Place Conversations, Dashboards and Documents first so people can reopen their work. Keep Datasets, Handbook and External tools in Resources, and Agents and Integrations in Automation. Team settings follow the links at the bottom. The two consoles share `NavigationGroup`, row sizes and current-page styles. The collapsed rail keeps accessible names and shows hints beside the icons. In a mobile drawer, cancelling returns focus to its trigger and navigation moves focus to the destination.

Workbench links encode UUID path segments as 22-character Base64URL codes with alphanumeric starts. Use `spaceHref` or `space.href` to build links and `workspaceRouteID` to read UUID parameters. Existing UUID links are accepted and replaced with the short form after entering the space. API calls, cache keys and analytics use UUIDs. Personal space, preset keys, panel IDs, share tokens, query strings and fragments keep their own formats.

## Choosing a page structure

| User task | Component | Module supplies |
| --- | --- | --- |
| Browse a collection and open an item | `WorkPane` with `directoryIndex` | Collection URL, list content, selected route, collection actions and detail editor |
| Search a collection of links | `ResourceDirectory` and `ResourceDirectoryLink` | Search state, optional column labels, row names, metadata and destinations |
| Browse a hierarchy | `WorkPane`, `DirectoryToolbar` and a domain-specific tree | Parentage, ordering, tree commands and accessible names |
| Work in a full-width tool | `PageHead` and a route-owned body | Title, target, actions and editor |
| Open an inspector beside an editor | `usePanelResize` and `PanelResize` | Side, width limits, storage key and the focused item |
| Edit a form or show a dialog | `@console/components/ui` | Labels, validation, actions and save policy |

A collection action such as **New page** goes in `listAction`. Item actions such as **Publish** go in the editor's header via `useHeadSlot` or the pane's `action` slot. On a wide split view the collection commands sit above the directory. Compact views keep the current editor mounted while the user visits its list. Route-specific editors can use `auxiliary` for a peer pane, as the conversation does for artifacts.

The **Conversations** navigation item opens the Agent composer in the current space. **All conversations** opens its searchable directory. An individual conversation retains its own history pane and optional artifacts. A page can omit the `WorkPane` panel when the task needs the full content surface.

## Visual roles

`PageHead` owns the height, insets and typography of the title row. Top-level pages use `variant="page"` with a `.wb-page-title` heading. `WorkPane` selects it for a directory index and for a compact layout showing the directory. A full-width landing page can request it through `headVariant`. The page header is 48px tall with a 1.125rem heading and a bottom divider at every width.

Detail and editing routes use the compact workspace header. A resource name in that header uses `.wb-resource-title` for display and inline renaming. The conversation and its artifacts share a top edge on wide screens. In a document's reading view the article owns its title.

`packages/console/src/styles.css` defines the light and dark palettes shared with Admin. `apps/workbench/src/design/foundation.css` maps those colors to Workbench roles and defines type sizes, control and row heights and page insets. Use semantic roles for canvas, editing surface, navigation selection, focus and feedback. Defining a role at the root also makes it available to portaled menus and dialogs. Route styles belong with the module and describe its layout.

The page host provides one primary background for lists, reading views, editors and open content panes. Divide open panes with borders or resize separators. The desktop navigation rail, table headers and selections use their own surface roles. The primary background is white in light mode and uses the same dark tone across pages in dark mode.

Give every main content area its own container. Use `.wb-content-frame` for a detail pane. Directory pages, SQL, chat and the Admin console have equivalent content containers. Measure full-height pane edges from the viewport's `--layout-column` pitch. Use `--wb-page-inset` once on the containing element for full-width rows. Keep the toolbar, status messages, dividers, tabs, list and canvas inside the same content edges. Page headers can span the pane with their controls aligned to those edges.

Use the width available within each pane for wrapping and responsive controls. An independently scrollable table or tab strip owns its overflow. Let menus, hints and chart tooltips render outside the scroll area. Verify the first and last controls after keyboard or pointer resizing and after switching between directory and detail views. The shared Playwright measurement in `scripts/content-grid.mjs` compares row edges with viewport columns across those states.

Directory rows use one line. The name has priority over secondary columns as space decreases. Provide the full name through the link or button, and let descriptions and long values wrap in details. Use container queries for panes that the reader can resize independently of the viewport. Supply interface strings through both locale catalogs. Resource names and user-authored text retain their own content-language rules.

Use `DirectoryToolbar` for directory search. Start the field on the same inset as the page title, one content gap below the divider. Any view switch or status follows search in reading order and moves below it when space runs out. The same toolbar uses the narrower inset when shown beside a detail pane.

Use icons alone for familiar toolbar actions when the surrounding page identifies the object. Give each icon action a localized accessible name and a tooltip. Keep visible labels for choices where wording communicates the outcome, including publishing and confirming a removal.

Put supplemental explanations in `Field.help` or `InfoTip` beside the relevant label or heading. Keep validation, loading and empty states, and consequential changes visible. Use `Field.hint` for instructions that affect the current action and make those short. On dialogs, use `help` for reference text and `description` for the identity of the item or the outcome being confirmed.

## Data and editing

Searchable paginated directories use `useDirectoryQuery` for the server term. Include the space, filter and term in the query key. Counts and pagination belong to the same authorized query. The document library keeps its search and view in the URL and paginates individual pages. Its outline paginates root nodes together with their descendants and filters the loaded branches.

The full dataset directory owns the domain filter. The detail sidebar lists datasets from the selected dataset's domain, or from the standalone collection. Its search uses that scope. Closing details restores the full directory's last filters.

An editor owns its draft, revision and save semantics. The document editor provides the same preview, draft and publication behavior inside Documents and conversation artifacts. The dashboard editor owns layout and filters. The dataset SQL workbench uses the compliant query runner. These behaviors can evolve independently of the shell.

Use a single drawer to inspect or configure a saved item alongside its list. Keep filtering, counts and creation in the list toolbar. Use a modal for confirming a destructive operation or choosing a temporary filter value. A configuration drawer with unsaved changes asks before closing. Its footer applies the draft to the owning editor or saves it through the API, matching the label on the action.

Size drawers and modals by their usable content width. Align the title, form and footer to the same viewport columns, then extend the frame outwards for padding. A nested drawer shares the trailing content edge of its host. Keep horizontal spacing on the shared surface so container queries measure the actual form width.

Use the shared Monaco code field for embedded SQL expressions, raw JSON and Markdown source. Associate help and validation messages with the field. Keep code in collection rows to a single-line preview that opens the editor.

The document reading view gives the title and body the main content area. Document settings show who can read the published page. In edit mode the owner of a personal document can change its audience. Group documents inherit access from their group. Editing exposes the draft title, source and preview layout, save state and Publish action. Both views render the same article component. Report filters belong inside the article and refresh the data for the figures that use them.
