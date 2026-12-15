import { CARD_HIDDEN, captureElement } from '../../../chart-spec/export/capture'
import { fitImageTable } from './imageTable'
import './export.css'

const PARTS = '.wb-image-heading, .wb-image-group, .wb-dashboard-card, .wb-dashboard-section-empty, .wb-dashboard-empty-state'

function pending(flow: HTMLElement) {
  return Boolean(flow.querySelector('[data-reading]')) ||
    [...flow.querySelectorAll('.wb-chart-canvas')].some((host) =>
      !host.querySelector('.wb-chart-legend-empty') && (!host.hasAttribute('data-drawn') || !host.querySelector('canvas')))
}

/** A refresh can leave the previous answer on screen until its replacement arrives. */
export async function waitForBoard(flow: HTMLElement) {
  const deadline = Date.now() + 15_000
  while (flow.isConnected && pending(flow)) {
    if (Date.now() >= deadline) return 'timeout'
    await new Promise((resolve) => setTimeout(resolve, 100))
  }
  if (!flow.isConnected) return 'detached'
  flow.querySelectorAll('canvas').forEach((canvas) => canvas.dispatchEvent(new CustomEvent('wb:capture', { bubbles: true })))
  await document.fonts?.ready
  await new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve)))
  if (!flow.isConnected) return 'detached'
  if (pending(flow)) return 'timeout'
  return flow.querySelector('.wb-chart-bad, .wb-prometheus-panel-error') ? 'failed' : 'ready'
}

// Export the full human-readable conditions in the same order as the group.
// A condition's title may contain help text, and the compact buttons may show
// only a count or a shortened range.
export function groupImageSummary(head: Element) {
  return [...head.querySelectorAll('.wb-group-condition, .wb-group-filter-value[data-active]')]
    .map((item) => (item.getAttribute('aria-label') ?? item.textContent)?.trim())
    .filter(Boolean).join('   /   ')
}

/** Build an inert copy of the rendered board. Removing controls on the real board
 *  changes the available chart size and would disturb the user's scroll position. */
function snapshot(flow: HTMLElement, title: string) {
  const page = document.createElement('div')
  page.inert = true
  page.className = 'wb-dashboard-content wb-dashboard-image'
  const header = document.createElement('header')
  header.className = 'wb-image-heading'
  const heading = document.createElement('h1')
  heading.textContent = title
  header.append(heading)
  const description = flow.querySelector('.wb-dashboard-description')
  if (description) header.append(description.cloneNode(true))
  page.append(header)
  const source = flow.querySelector<HTMLElement>('.wb-dashboard-board, .wb-dashboard-empty-state')
  if (!source) return
  const board = source.cloneNode(true) as HTMLElement
  const first = source.querySelector('.wb-dashboard-grid, .wb-dashboard-section') ?? source
  const width = first.getBoundingClientRect().width
  page.style.width = `${Math.max(320, Math.ceil(width)) + 48}px`
  page.append(board)
  const originals = source.querySelectorAll('canvas')
  board.querySelectorAll('canvas').forEach((canvas, index) => {
    const live = originals[index]
    if (live.width && live.height) canvas.getContext('2d')?.drawImage(live, 0, 0)
  })
  const grids = source.querySelectorAll<HTMLElement>('.wb-dashboard-grid')
  board.querySelectorAll<HTMLElement>('.wb-dashboard-grid').forEach((grid, index) => {
    const live = grids[index]
    grid.removeAttribute('data-editable')
    if (getComputedStyle(live).gridTemplateColumns.trim().split(/\s+/).length === 1) grid.dataset.stacked = ''
  })
  const cards = source.querySelectorAll<HTMLElement>('.wb-dashboard-card')
  board.querySelectorAll<HTMLElement>('.wb-dashboard-card').forEach((card, index) => {
    const live = cards[index]
    card.style.minHeight = `${live.offsetHeight}px`
    const frame = card.querySelector<HTMLElement>('.wb-chart-frame')
    const plot = live.querySelector<HTMLElement>('.wb-chart-frame')
    if (plot && frame) frame.style.minHeight = `${plot.offsetHeight}px`
  })
  board.querySelectorAll('.wb-dashboard-section-head').forEach((head) => {
    const group = document.createElement('header')
    group.className = 'wb-image-group'
    const name = document.createElement('h2')
    name.textContent = head.querySelector('.wb-dashboard-section-title')?.textContent ?? ''
    group.append(name)
    const filters = groupImageSummary(head)
    if (filters) {
      const summary = document.createElement('p')
      summary.textContent = filters
      group.append(summary)
    }
    head.replaceWith(group)
  })
  board.querySelectorAll(CARD_HIDDEN + ', .wb-chart-pager button, .wb-chart-sort-arrow, .wb-dashboard-empty-state button').forEach((node) => node.remove())
  board.querySelectorAll('[id]').forEach((node) => node.removeAttribute('id'))
  return page
}

/** Paint one card at a time. The full PNG may be taller than the viewport or a single SVG. */
export async function captureBoard(flow: HTMLElement, title: string): Promise<HTMLCanvasElement | null> {
  const page = snapshot(flow, title)
  if (!page) return null
  document.body.append(page)
  try {
    page.querySelectorAll<HTMLTableElement>('.wb-chart-scroll > table').forEach(fitImageTable)
    const origin = page.getBoundingClientRect()
    const width = Math.ceil(origin.width)
    const height = Math.ceil(origin.height)
    if (width < 1 || height < 1) return null
    const scale = Math.min(2, 16000 / width, 16000 / height, Math.sqrt(32_000_000 / (width * height)))
    const out = document.createElement('canvas')
    out.width = Math.max(1, Math.round(width * scale))
    out.height = Math.max(1, Math.round(height * scale))
    const context = out.getContext('2d')
    if (!context) return null
    context.scale(scale, scale)
    context.fillStyle = getComputedStyle(page).backgroundColor
    context.fillRect(0, 0, width, height)
    for (const part of page.querySelectorAll<HTMLElement>(PARTS)) {
      const rect = part.getBoundingClientRect()
      if (!rect.width || !rect.height) continue
      const image = await captureElement(part, {
        hideCanvases: true, paintCanvases: true, clipCanvases: true, fitRect: true, transparent: true,
      })
      if (!image) return null
      context.drawImage(image, rect.left - origin.left, rect.top - origin.top, rect.width, rect.height)
      image.width = 0
    }
    return out
  } finally {
    page.remove()
  }
}

function download(blob: Blob, name: string): void {
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = name
  link.click()
  URL.revokeObjectURL(url)
}

export async function savePng(board: HTMLCanvasElement, name: string) {
  const image = await new Promise<Blob | null>((resolve) => board.toBlob(resolve, 'image/png'))
  if (!image) throw new Error('Could not encode the dashboard')
  download(image, name)
}
