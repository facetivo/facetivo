// One board, as one file: an image, a PDF or a self-contained HTML page. The page is drawn from its
// own DOM — canvases are replaced by the pictures they hold — so tables, figures and charts all end
// up in the same export.

const HIDDEN = [
  '.wb-dashboard-card-tools',
  '.wb-dashboard-card-grip',
  '.wb-chart-menu',
  '.wb-chart-toast',
  '.wb-chart-refresh',
  '.wb-chart-sql-toggle',
  '.wb-chart-icon-button',
  '.wb-dashboard-filter-add',
  '.wb-dashboard-filter-newrow',
  '.wb-dashboard-filter-row-drop',
  '.wb-dashboard-layout-tools',
  '.wb-dashboard-undo',
  '.wb-dashboard-inline-status',
].join(',')

/** The board as a canvas, at twice the page's resolution where the board is small enough. */
export async function captureBoard(element: HTMLElement): Promise<HTMLCanvasElement | null> {
  const width = Math.ceil(element.scrollWidth || element.getBoundingClientRect().width)
  const height = Math.ceil(element.scrollHeight || element.getBoundingClientRect().height)
  if (width < 1 || height < 1) return null
  // A foreignObject cannot be trusted to decode pictures inside it before the outer SVG loads, so
  // canvases are hidden in the DOM layer and painted directly onto the result afterwards.
  const canvases = [...element.querySelectorAll('canvas')].map((canvas) => ({
    canvas,
    rect: canvas.getBoundingClientRect(),
  }))
  const clone = element.cloneNode(true) as HTMLElement
  // Styles are walked before anything is removed: the two trees must still have the same children.
  await inlineStyles(element, clone)
  clone.querySelectorAll(HIDDEN).forEach((one) => one.remove())
  clone.querySelectorAll('canvas').forEach((one) => {
    one.style.visibility = 'hidden'
  })
  clone.style.width = `${width}px`
  clone.style.height = `${height}px`
  clone.style.overflow = 'hidden'

  const markup = new XMLSerializer().serializeToString(clone)
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}"><foreignObject width="100%" height="100%"><div xmlns="http://www.w3.org/1999/xhtml">${markup}</div></foreignObject></svg>`
  const image = new Image()
  const loaded = new Promise<void>((resolve, reject) => {
    image.onload = () => resolve()
    image.onerror = () => reject(new Error('The board could not be drawn.'))
  })
  image.src = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`
  try {
    await loaded
  } catch {
    return null
  }

  const scale = Math.min(2, 16000 / width, 16000 / height)
  const out = document.createElement('canvas')
  out.width = Math.max(1, Math.round(width * scale))
  out.height = Math.max(1, Math.round(height * scale))
  const ctx = out.getContext('2d')
  if (!ctx) return null
  ctx.scale(scale, scale)
  const page = getComputedStyle(element).backgroundColor
  ctx.fillStyle = page === 'rgba(0, 0, 0, 0)' ? '#ffffff' : page
  ctx.fillRect(0, 0, width, height)
  ctx.drawImage(image, 0, 0, width, height)
  // The charts over the DOM layer, at the place they occupy in the board's own scroll content.
  const origin = element.getBoundingClientRect()
  const offsetX = element.scrollLeft
  const offsetY = element.scrollTop
  for (const { canvas, rect } of canvases) {
    if (rect.width < 1 || rect.height < 1 || canvas.width < 1 || canvas.height < 1) continue
    // A canvas can be taller than the card that clips it; without the same clip its axis labels
    // would be painted over the card below it.
    const card = canvas.closest('.wb-dashboard-card')?.getBoundingClientRect()
    ctx.save()
    if (card) {
      ctx.beginPath()
      ctx.rect(
        card.left - origin.left + offsetX,
        card.top - origin.top + offsetY,
        card.width,
        card.height,
      )
      ctx.clip()
    }
    ctx.drawImage(
      canvas,
      rect.left - origin.left + offsetX,
      rect.top - origin.top + offsetY,
      rect.width,
      rect.height,
    )
    ctx.restore()
  }
  return out
}

/** Every element's computed style, inline: the clone must not depend on the page it came from. */
async function inlineStyles(source: Element, target: HTMLElement): Promise<void> {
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
    if (from.classList.contains('wb-chart-scroll')) to.style.overflow = 'hidden'
    for (let at = 0; at < from.children.length; at += 1) {
      const child = from.children[at]
      const copy = to.children[at]
      if (child && copy) pairs.push([child, copy as HTMLElement])
    }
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

export function savePng(board: HTMLCanvasElement, name: string): void {
  board.toBlob((blob) => {
    if (blob) download(blob, name)
  }, 'image/png')
}

export function saveHtml(board: HTMLCanvasElement, name: string, title: string): void {
  const image = board.toDataURL('image/png')
  const html = `<!doctype html><html lang="zh"><head><meta charset="utf-8"><title>${escapeHtml(title)}</title>
<style>body{margin:0;padding:24px;background:#f3f4f6;font:14px system-ui,-apple-system,"Segoe UI",sans-serif;color:#111827}h1{margin:0 0 16px;font-size:18px}img{display:block;max-width:100%;height:auto;background:#fff;border-radius:12px;box-shadow:0 1px 3px rgb(0 0 0 / 12%)}</style>
</head><body><h1>${escapeHtml(title)}</h1><img src="${image}" alt="${escapeHtml(title)}"></body></html>`
  download(new Blob([html], { type: 'text/html;charset=utf-8' }), name)
}

export function savePdf(board: HTMLCanvasElement, name: string, cssWidth: number, cssHeight: number): void {
  // A PDF page sized to the picture, with the picture as one JPEG — a board is read whole, not
  // paginated, and every viewer can print a single page that is as large as the board.
  const image = board.toDataURL('image/jpeg', 0.92)
  const binary = atob(image.split(',')[1])
  const bytes = new Uint8Array(binary.length)
  for (let at = 0; at < binary.length; at += 1) bytes[at] = binary.charCodeAt(at)
  const width = Math.max(1, Math.round(cssWidth * 0.75))
  const height = Math.max(1, Math.round(cssHeight * 0.75))
  const content = `q\n${width} 0 0 ${height} 0 0 cm\n/Im0 Do\nQ\n`
  const encoder = new TextEncoder()
  const chunks: Uint8Array[] = []
  const offsets: number[] = []
  let length = 0
  const push = (part: string | Uint8Array) => {
    const data = typeof part === 'string' ? encoder.encode(part) : part
    chunks.push(data)
    length += data.length
  }
  const object = (id: number, body: string) => {
    offsets[id] = length
    push(`${id} 0 obj\n${body}\nendobj\n`)
  }
  push('%PDF-1.4\n')
  object(1, '<< /Type /Catalog /Pages 2 0 R >>')
  object(2, '<< /Type /Pages /Kids [3 0 R] /Count 1 >>')
  object(
    3,
    `<< /Type /Page /Parent 2 0 R /MediaBox [0 0 ${width} ${height}] /Resources << /XObject << /Im0 4 0 R >> >> /Contents 5 0 R >>`,
  )
  offsets[4] = length
  push(`4 0 obj\n<< /Type /XObject /Subtype /Image /Width ${board.width} /Height ${board.height} /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length ${bytes.length} >>\nstream\n`)
  push(bytes)
  push('\nendstream\nendobj\n')
  object(5, `<< /Length ${content.length} >>\nstream\n${content}endstream`)
  const xref = length
  push(`xref\n0 6\n0000000000 65535 f \n${[1, 2, 3, 4, 5].map((id) => `${String(offsets[id]).padStart(10, '0')} 00000 n \n`).join('')}`)
  push(`trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF\n`)
  download(new Blob(chunks as unknown as BlobPart[], { type: 'application/pdf' }), name)
}

function escapeHtml(text: string): string {
  return text.replace(/[&<>"']/g, (one) => `&#${one.charCodeAt(0)};`)
}
