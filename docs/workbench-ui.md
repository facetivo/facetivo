# Workbench UI

A Workbench URL identifies the current space and resource. The shell owns space switching, the account menu and primary navigation. Each route owns its data and its page commands. The same components render personal and group spaces.

## Choosing a page structure

| User task | Component | Module supplies |
| --- | --- | --- |
| Browse a collection and open an item | `WorkPane` with `directoryIndex` | Collection URL, list content, selected route, collection actions and detail editor |
| Search a collection of links | `ResourceDirectory` and `ResourceDirectoryLink` | Search state, optional column labels, row names, metadata and destinations |
| Browse a hierarchy | `WorkPane`, `PanelSearch` and a domain-specific tree | Parentage, ordering, tree commands and accessible names |
| Work in a full-width tool | `PageHead` and a route-owned body | Title, target, actions and editor |
| Open an inspector beside an editor | `usePanelResize` and `PanelResize` | Side, width limits, storage key and the focused item |
| Edit a form or show a dialog | `@console/components/ui` | Labels, validation, actions and save policy |

A collection action such as **New page** goes in `listAction`. Item actions such as **Publish** go in the editor's header via `useHeadSlot` or the pane's `action` slot. On a wide split view the collection commands sit above the directory. Compact views keep the current editor mounted while the user visits its list. Route-specific editors can use `auxiliary` for a peer pane, as the conversation does for artifacts.

The **Conversations** navigation item opens the Agent composer in the current space. **All conversations** opens its searchable directory. An individual conversation retains its own history pane and optional artifacts. A page can omit the `WorkPane` panel when the task needs the full content surface.

## Visual roles

`PageHead` owns the height, insets and typography of the title row. Top-level pages use `variant="page"` with a `.wb-page-title` heading. `WorkPane` selects it for a directory index and for a compact layout showing the directory. A full-width landing page can request it through `headVariant`. The page header is 48px tall with a 16px heading and a bottom divider at every width.

Detail and editing routes use the compact workspace header. A resource name in that header uses `.wb-resource-title` for display and inline renaming. The conversation and its artifacts share a top edge on wide screens. In a document's reading view the article owns its title.

`apps/workbench/src/design/foundation.css` defines both palettes, type sizes, control and row heights, page insets and the shared console color mappings. Use semantic roles for canvas, editing surface, navigation selection, focus and feedback. Defining a role at the root also makes it available to portaled menus and dialogs. Route styles belong with the module and describe its layout.

The page host provides one primary background for lists, reading views, editors and open content panes. Divide open panes with borders or resize separators. The desktop navigation rail, table headers and selections use their own surface roles. The primary background is white in light mode and uses the same dark tone across pages in dark mode.

Directory rows use one line. The name has priority over secondary columns as space decreases. Provide the full name through the link or button, and let descriptions and long values wrap in details. Use container queries for panes that the reader can resize independently of the viewport. Supply interface strings through both locale catalogs. Resource names and user-authored text retain their own content-language rules.

Use icons alone for familiar toolbar actions when the surrounding page identifies the object. Give each icon action a localized accessible name and a tooltip. Keep visible labels for choices where wording communicates the outcome, including publishing and confirming a removal.

## Data and editing

Searchable paginated directories use `useDirectoryQuery` for the server term. Include the space, filter and term in the query key. Counts and pagination belong to the same authorized query. The document library keeps its search and view in the URL and paginates individual pages. Its outline paginates root nodes together with their descendants and filters the loaded branches.

An editor owns its draft, revision and save semantics. The document editor provides the same preview, draft and publication behavior inside Documents and conversation artifacts. The dashboard editor owns layout and filters. The dataset SQL workbench uses the compliant query runner. These behaviors can evolve independently of the shell.

The document reading view gives the title and body the main content area. Document settings show who can read the published page. In edit mode the owner of a personal document can change its audience. Group documents inherit access from their group. Editing exposes the draft title, source and preview layout, save state and Publish action. Both views render the same article component. Report filters belong inside the article and refresh the data for the figures that use them.
