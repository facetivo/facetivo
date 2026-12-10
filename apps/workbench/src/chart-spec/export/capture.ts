// One DOM element as a picture. The clone carries its computed styles, its canvases are either
// hidden for the caller to paint later or left to the DOM, and the whole thing is drawn through an
// SVG foreignObject onto a canvas.

/** Controls that belong to the card's chrome, not its answer. */
export const CARD_HIDDEN = [
  '.wb-dashboard-card-tools',
  '.wb-dashboard-card-grip',
  '.wb-dashboard-card-placement',
  '.wb-chart-menu',
  '.wb-chart-toast',
  '.wb-chart-refresh',
  '.wb-chart-sql-toggle',
  '.wb-chart-icon-button',
].join(',')

/** The card-level controls plus the board's own editing furniture. */
export const BOARD_HIDDEN = [
  CARD_HIDDEN,
  '.wb-dashboard-filter-add',
  '.wb-dashboard-filter-newrow',
  '.wb-dashboard-filter-row-drop',
  '.wb-dashboard-filter-drop',
  '.wb-group-filter-edit',
  '.wb-dashboard-section-actions',
  '.wb-dashboard-undo',
  '.wb-dashboard-inline-status',
  '.wb-dashboard-section-head .wb-dashboard-card-act',
  '.wb-dashboard-empty-state > :is(p, button)',
].join(',')

export interface CaptureOptions {
  /** Elements removed from the clone before it is drawn. */
  hidden?: string
  /** Grow the root to the scroll content of its table bodies, instead of clipping them. */
  expand?: boolean
  /** Hide canvases in the clone; the caller paints them over the result. */
  hideCanvases?: boolean
  /** Paint the original canvases over the result after the DOM layer. */
  paintCanvases?: boolean
  /** Clip each painted canvas to the card that contains it. */
  clipCanvases?: boolean
  /** Attributes removed from the cloned root, so an editing state is not drawn. */
  stripAttributes?: string[]
  /** The largest bitmap edge, before the 2x cap. */
  maxEdge?: number
  /** Size the picture to the element's box on the page instead of its scroll content. */
  fitRect?: boolean
  /** Leave the background unpainted, for a piece drawn over a page that already has one. */
  transparent?: boolean
}

export async function captureElement(
  element: HTMLElement,
  options: CaptureOptions = {},
): Promise<HTMLCanvasElement | null> {
  const rect = element.getBoundingClientRect()
  if (rect.width < 1 || rect.height < 1) return null
  const scrollers = options.expand
    ? [...element.querySelectorAll<HTMLElement>('.wb-chart-scroll')]
    : []
  const extraWidth = options.expand
    ? Math.min(1600, Math.max(0, ...scrollers.map((one) => one.scrollWidth - one.clientWidth)))
    : 0
  const extraHeight = options.expand
    ? Math.min(1600, Math.max(0, ...scrollers.map((one) => one.scrollHeight - one.clientHeight)))
    : 0
  const width = Math.ceil(
    options.expand ? rect.width + extraWidth : options.fitRect ? rect.width : element.scrollWidth || rect.width,
  )
  const height = Math.ceil(
    options.expand ? rect.height + extraHeight : options.fitRect ? rect.height : element.scrollHeight || rect.height,
  )
  if (width < 1 || height < 1) return null

  const canvases = options.paintCanvases
    ? [...element.querySelectorAll('canvas')].map((canvas) => ({
        canvas,
        rect: canvas.getBoundingClientRect(),
      }))
    : []

  const clone = element.cloneNode(true) as HTMLElement
  // Styles are walked before anything is removed: the two trees must still have the same children.
  await inlineStyles(element, clone, options.expand === true)
  if (options.hidden) clone.querySelectorAll(options.hidden).forEach((one) => one.remove())
  options.stripAttributes?.forEach((name) => {
    clone.removeAttribute(name)
    clone.querySelectorAll(`[${name}]`).forEach((one) => one.removeAttribute(name))
  })
  if (options.hideCanvases) {
    clone.querySelectorAll('canvas').forEach((one) => {
      one.style.visibility = 'hidden'
    })
  }
  clone.style.width = `${width}px`
  clone.style.height = `${height}px`
  clone.style.overflow = 'hidden'
  // Drawn on its own, at its own origin: whatever placed it on the page does not apply here.
  clone.style.margin = '0'
  clone.style.position = 'static'
  clone.style.transform = 'none'

  const markup = new XMLSerializer().serializeToString(clone)
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}"><foreignObject width="100%" height="100%"><div xmlns="http://www.w3.org/1999/xhtml">${markup}</div></foreignObject></svg>`
  const image = new Image()
  const loaded = new Promise<void>((resolve, reject) => {
    image.onload = () => resolve()
    image.onerror = () => reject(new Error('The element could not be drawn.'))
  })
  image.src = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`
  try {
    await loaded
  } catch {
    return null
  }

  const scale = Math.min(2, (options.maxEdge ?? 16000) / width, (options.maxEdge ?? 16000) / height)
  const out = document.createElement('canvas')
  out.width = Math.max(1, Math.round(width * scale))
  out.height = Math.max(1, Math.round(height * scale))
  const ctx = out.getContext('2d')
  if (!ctx) return null
  ctx.scale(scale, scale)
  if (!options.transparent) {
    const page = getComputedStyle(element).backgroundColor
    ctx.fillStyle = page === 'rgba(0, 0, 0, 0)' ? '#ffffff' : page
    ctx.fillRect(0, 0, width, height)
  }
  ctx.drawImage(image, 0, 0, width, height)

  if (canvases.length > 0) {
    const origin = element.getBoundingClientRect()
    const offsetX = element.scrollLeft
    const offsetY = element.scrollTop
    for (const { canvas, rect: at } of canvases) {
      if (at.width < 1 || at.height < 1 || canvas.width < 1 || canvas.height < 1) continue
      ctx.save()
      if (options.clipCanvases) {
        // Clip to the card's body, not its outer rect: the canvas is painted after the DOM layer and
        // an outer clip would cover the border and let labels reach the rounded edge.
        const body = canvas.closest('.wb-dashboard-card-body')?.getBoundingClientRect()
        if (body) {
          ctx.beginPath()
          ctx.rect(
            body.left - origin.left + offsetX,
            body.top - origin.top + offsetY,
            body.width,
            body.height,
          )
          ctx.clip()
        }
      }
      ctx.drawImage(
        canvas,
        at.left - origin.left + offsetX,
        at.top - origin.top + offsetY,
        at.width,
        at.height,
      )
      ctx.restore()
    }
  }
  return out
}

/** Every element's computed style, inline: the clone must not depend on the page it came from. */
async function inlineStyles(source: Element, target: HTMLElement, expand: boolean): Promise<void> {
  const pairs: [Element, HTMLElement][] = [[source, target]]
  while (pairs.length > 0) {
    const [from, to] = pairs.pop() as [Element, HTMLElement]
    const style = getComputedStyle(from)
    let css = ''
    for (let at = 0; at < style.length; at += 1) {
      const name = style[at]
      css += `${name}:${style.getPropertyValue(name)};`
    }
    to.setAttribute('style', css)
    // A picture has no scrollbars. When the caller expands the root, the table's full width is
    // drawn; otherwise the table is simply clipped where the card clips it.
    if (from.classList.contains('wb-chart-scroll')) {
      to.style.overflow = 'hidden'
      if (expand) to.style.maxHeight = 'none'
    }
    for (let at = 0; at < from.children.length; at += 1) {
      const child = from.children[at]
      const copy = to.children[at]
      if (child && copy) pairs.push([child, copy as HTMLElement])
    }
  }
}
