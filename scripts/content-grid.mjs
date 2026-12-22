// Passed to Playwright's page.evaluate. Measure the row itself, including its
// border and background, even when the outer page has no horizontal scrollbar.
export function measureContentGrid() {
  const style = getComputedStyle(document.documentElement)
  const pitch = innerWidth / Number(style.getPropertyValue('--layout-column-count'))
  const pixels = value => parseFloat(value) * (value.endsWith('rem') ? parseFloat(style.fontSize) : 1)
  const gutter = pixels(style.getPropertyValue('--layout-column-gap').trim()) / 2
  const inset = pitch + gutter
  // SQL pane boundaries follow the viewport grid. Their controls share the catalog's local padding.
  const sqlInset = pixels(style.getPropertyValue('--theme-space-normal').trim())
  const visible = node => node.getClientRects().length && node.clientWidth && !node.closest('[inert], [hidden]')
  const errors = []
  let checked = 0
  const edge = (element, name, actual, expected, tolerance = 1) => {
    checked++
    if (!Number.isFinite(expected) || Math.abs(actual - expected) > tolerance) {
      errors.push({ element: element.className, name, actual, expected })
    }
  }
  const frames = [
    ['.wb-dashboard-workspace', '.wb-mobile-edit-notice, .wb-dashboard-edit-toolbar, .wb-dashboard-flow, .wb-dashboard-inline-status, .wb-dashboard-section-head, .wb-dashboard-grid'],
    ['.wb-dataset-inspector', ':scope > .tabs, .wb-dataset-field-toolbar, .wb-dataset-tab-panel, .wb-dataset-inspector-scroll, .dataset-field-tree, .wb-dataset-analysis, .wb-analysis-controls, .wb-analysis-tools, .wb-analysis-condition, .wb-dataset-analysis > .wb-chart'],
    ['.wb-doc[data-variant="page"]', '.wb-document-toolbar, .wb-doc-notice, .wb-doc-reading, .wb-doc-panes'],
    ['.sql-workbench-page .sql-workbench-center', '.sql-workbench-toolbar, .sql-workbench-editor, .sql-workbench-output, .sql-workbench-results-head', sqlInset],
    ['.wb-explore-canvas', '.wb-explore-slots, .wb-explore-preview, .wb-prometheus-toolbar, .wb-prometheus-preview, .wb-prometheus-query-bank'],
    ['.ag-workspace', '.ag-tabs, .ag-scroll, .ag-column'],
    ['.handbook-reader', '.handbook-reader-details, :scope > .wb-markdown'],
    ['.handbook-editor, .configuration-preset .preset-form', ':scope > .field, .preset-body-toolbar, .preset-body-section, .configuration-disclosure, .handbook-edit-footer'],
    ['.wb-settings', '.wb-settings-section'],
    ['.user-guide-scroll', '.user-guide'],
    ['.wb-content-chat .wb-landing', '.wb-landing-intro, .wb-composer-band'],
    ['.wb-content-chat .wb-thread, .wb-content-chat > :is(.wb-composer-band, .wb-option-band)', ':scope > :is(.wb-groups, .wb-composer, .wb-share-bar, .wb-option-list)'],
    ['.wb-shared > .wb-thread', ':scope > :is(.wb-shared-head, .wb-msg)'],
    ['.wb-main:is([data-directory-index], [data-list-view])', '.resource-directory-tools, .resource-directory-list, .resource-directory-head, .wb-dataset-directory-group, .resource-directory-tabs, .wb-member-list'],
    ['#admin-main', [
      ':scope > .section, :scope > .access-page, :scope > .admin-overview, :scope > .user-guide-context, :scope > .card.panel',
      ':scope > .section > :is(.toolbar, .access-list, .table-card, .table-scroll, .pagination, .dataset-domain-layout, .query-log-scope)',
      ':scope > .activity-page, .activity-page > .activity-heading, .activity-page > .activity-totals, .activity-page > .tabs, .activity-panel, .activity-list > .activity-row',
      '.activity-home, .activity-home > .activity-heading, .activity-home > .activity-totals, .activity-home-grid',
      '.admin-datasets .dataset-domain-groups > section, .dataset-admin-rows > .admin-resource-row',
      '.access-page > .tabs, .access-tab > .access-toolbar, .audit-entities-toolbar, .audit-event-list, .audit-search-row',
      ':scope > .sql-workbench, .sql-workbench-head, .sql-workbench-body',
    ].join(', ')],
  ]
  for (const [selector, rows, rowInset = inset] of frames) {
    for (const frame of document.querySelectorAll(selector)) {
      if (!visible(frame) || frame.closest('.wb-artifacts, [role="dialog"]')) continue
      const box = frame.getBoundingClientRect()
      const left = Math.round(box.left / pitch) * pitch
      const right = Math.round(box.right / pitch) * pitch
      edge(frame, 'frame left', box.left, left)
      edge(frame, 'frame right', box.right, right)
      const start = left + rowInset
      const end = right - rowInset
      for (const row of frame.querySelectorAll(rows)) {
        if (!visible(row) || row.closest('[role="dialog"]')) continue
        const bounds = row.getBoundingClientRect()
        edge(row, 'left', bounds.left, start)
        edge(row, 'right', bounds.right, end)
      }
      const header = frame.closest('.wb-main')?.querySelector(':scope > .wb-main-head')
      if (header?.querySelector('.wb-directory-commands') && frame.matches('.wb-content-frame')) {
        const slot = header.querySelector('.wb-main-slot')
        if (slot && visible(slot)) edge(slot, 'title', slot.getBoundingClientRect().left, start)
      }
    }
  }
  for (const chat of document.querySelectorAll('.wb-content-chat.wb-conversation')) {
    const thread = chat.querySelector('.wb-thread')
    if (!thread || !visible(thread)) continue
    const box = thread.getBoundingClientRect()
    for (const row of chat.querySelectorAll(':scope > :is(.wb-connection-state, .wb-turn-error)')) {
      if (!visible(row)) continue
      const bounds = row.getBoundingClientRect()
      edge(row, 'notice left', bounds.left, box.left + inset)
      edge(row, 'notice right', bounds.right, box.right - inset)
    }
  }
  for (const head of document.querySelectorAll('.sql-workbench-page .sql-workbench-head')) {
    if (!visible(head)) continue
    const box = head.getBoundingClientRect()
    const back = head.querySelector('.sql-workbench-heading a')
    const actions = head.querySelector('.sql-workbench-actions')
    const catalog = head.parentElement.querySelector('.sql-workbench-catalog h2')
    const start = box.left + sqlInset
    if (catalog && visible(catalog)) edge(catalog, 'catalog title', catalog.getBoundingClientRect().left, start)
    // The SVG path is inset inside the link. Allow for the text's side bearing.
    edge(head, 'back chevron', back.querySelector('path').getBoundingClientRect().left, start, 2)
    edge(head, 'actions', actions.getBoundingClientRect().right, box.right - sqlInset)
  }
  for (const handle of document.querySelectorAll('.panel-resize[aria-controls]')) {
    if (!visible(handle)) continue
    const panel = document.getElementById(handle.getAttribute('aria-controls'))
    const box = handle.getBoundingClientRect()
    const center = box.left + box.width / 2
    edge(handle, 'divider on grid', center, Math.round(center / pitch) * pitch)
    if (!panel || !visible(panel)) {
      errors.push({ element: handle.className, name: 'divider without a visible panel' })
      continue
    }
    const bounds = panel.getBoundingClientRect()
    const gap = panel.matches('.sidebar') ? 0 : gutter
    edge(panel, 'divider clearance', Math.min(Math.abs(bounds.right - center), Math.abs(bounds.left - center)), gap)
    edge(panel, 'allocated width', bounds.width + 2 * gap, Number(handle.getAttribute('aria-valuenow')))
  }
  for (const catalog of document.querySelectorAll('#admin-main .sql-workbench-catalog')) {
    if (!visible(catalog)) continue
    const schema = catalog.querySelector('select').getBoundingClientRect()
    const filter = catalog.querySelector('input').getBoundingClientRect()
    edge(catalog, 'schema to filter gap', filter.top - schema.bottom, pixels(style.getPropertyValue('--layout-row-gap').trim()))
    edge(catalog, 'filter height', filter.height, schema.height)
    edge(catalog, 'catalog width', catalog.scrollWidth, catalog.clientWidth)
    // A centred flex button can clip the start even when its box fits the list.
    const text = document.createRange()
    for (const row of catalog.querySelectorAll('li button, h3')) {
      if (!visible(row)) continue
      text.selectNodeContents(row)
      const box = row.getBoundingClientRect()
      const label = text.getBoundingClientRect()
      edge(row, 'identifier start', Math.min(label.left, box.left), box.left)
      edge(row, 'identifier end', Math.max(label.right, box.right), box.right)
      edge(row, 'identifier height', row.scrollHeight, row.clientHeight)
    }
  }
  for (const pane of document.querySelectorAll('#admin-main .sql-workbench-center')) {
    if (!visible(pane)) continue
    const bounds = pane.getBoundingClientRect()
    edge(pane, 'column start', bounds.left, Math.round(bounds.left / pitch) * pitch + gutter)
    edge(pane, 'column end', bounds.right, Math.round(bounds.right / pitch) * pitch - gutter)
    for (const row of pane.querySelectorAll('.sql-workbench-toolbar, .sql-workbench-editor, .sql-workbench-output')) {
      if (!visible(row)) continue
      const box = row.getBoundingClientRect()
      edge(row, 'left', box.left, bounds.left)
      edge(row, 'right', box.right, bounds.right)
    }
  }
  // A surface may extend past the columns. Its form, title and actions must
  // agree with the viewport grid, even when the host dialog is inert.
  const contentEdges = node => {
    const { left, right } = node.getBoundingClientRect()
    const css = getComputedStyle(node)
    return {
      left: left + parseFloat(css.borderLeftWidth) + parseFloat(css.paddingLeft),
      right: right - parseFloat(css.borderRightWidth) - parseFloat(css.paddingRight),
    }
  }
  for (const surface of document.querySelectorAll('.modal, .drawer')) {
    if (!visible(surface)) continue
    const { left, right } = contentEdges(surface)
    const start = Math.round((left - gutter) / pitch) * pitch + gutter
    const end = Math.round((right + gutter) / pitch) * pitch - gutter
    edge(surface, 'content start', left, start, 0.75)
    edge(surface, 'content end', right, end, 0.75)
    const parent = surface.closest('.overlay-in-dialog')?.parentElement
    if (parent) edge(surface, 'host content end', right, contentEdges(parent).right, 0.75)
    for (const row of surface.children) {
      if (!visible(row) || row.matches('.overlay')) continue
      const box = contentEdges(row)
      edge(row, 'row start', box.left, start, 0.75)
      edge(row, 'row end', box.right, end, 0.75)
      for (const child of row.children) {
        if (!visible(child) || ['fixed', 'absolute'].includes(getComputedStyle(child).position)) continue
        // The editor scrolls the focus ring with the form.
        const bounds = child.matches('.dataset-editor-view') ? contentEdges(child) : child.getBoundingClientRect()
        const full = child.matches('form, .dialog-stack, .dataset-editor-nav, .dataset-editor-view')
        const title = row.matches('header') && child === row.firstElementChild
        const close = row.matches('header') && child === row.lastElementChild
        edge(child, 'surface start', full || title ? bounds.left : Math.min(start, bounds.left), start, 0.75)
        edge(child, 'surface end', full || close ? bounds.right : Math.max(end, bounds.right), end, 0.75)
      }
    }
  }
  return { checked, errors }
}
