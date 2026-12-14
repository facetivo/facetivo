/** Repeat the row label and preserve spanning headers in multi-measure pivots. */
function strip(table: HTMLTableElement, pinned: number, start: number, end: number) {
  const copy = table.cloneNode(false) as HTMLTableElement
  for (const section of [table.tHead, ...table.tBodies, table.tFoot]) {
    if (!section) continue
    const body = section.cloneNode(false)
    for (const row of section.rows) {
      const next = row.cloneNode(false)
      // The first cell of a pivot spans both header rows.
      let at = section === table.tHead && row.sectionRowIndex === 1 ? 1 : 0
      for (const cell of row.cells) {
        const after = at + cell.colSpan
        const count = Math.max(0, Math.min(pinned, after) - at) +
          Math.max(0, Math.min(after, end) - Math.max(at, start))
        if (count) {
          const value = cell.cloneNode(true) as HTMLTableCellElement
          if (count !== cell.colSpan) value.colSpan = count
          // A comparison can end up on a different strip from its metric.
          if (value.dataset.metric) value.prepend(value.dataset.metric + ' · ')
          next.appendChild(value)
        }
        at = after
      }
      body.appendChild(next)
    }
    copy.append(body)
  }
  return copy
}

export function fitImageTable(table: HTMLTableElement) {
  const host = table.parentElement
  const first = table.tBodies[0]?.rows[0]
  if (!host || !first || host.scrollWidth <= host.clientWidth + 1) return
  const cells = [...first.cells]
  const indexed = cells[0]?.classList.contains('wb-chart-index')
  const pinned = indexed && cells.length > 1 && !cells[1].hasAttribute('data-num') ? 2 : 1
  const width = host.clientWidth
  // Measure once, then clone only the cells that belong to each strip.
  table.style.width = 'max-content'
  const sizes = cells.map((cell) => Math.ceil(cell.getBoundingClientRect().width))
  table.style.removeProperty('width')
  const available = width - sizes.slice(0, pinned).reduce((a, b) => a + b, 0)
  const pieces: HTMLTableElement[] = []
  for (let start = pinned; start < sizes.length;) {
    let end = start
    let left = available
    while (end < sizes.length && (left >= sizes[end] || end === start)) {
      left -= sizes[end++]
    }
    pieces.push(strip(table, pinned, start, end))
    start = end
  }
  if (pieces.length) table.replaceWith(...pieces)
  // An exceptionally long single value still has to fit a narrow card.
  for (const piece of pieces.length ? pieces : [table]) {
    if (piece.offsetWidth > width + 1) piece.dataset.wrapValues = ''
  }
}
