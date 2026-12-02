// One board, as one file: an image, a PDF or a self-contained HTML page.
//
// The board is not re-laid-out. Every visible piece — the filter bar, a section heading, a divider,
// a card — is drawn on its own at its own size and placed where it sits on the page, so nothing can
// drift: a chart is always painted inside the card it is in on screen.

import { BOARD_HIDDEN, captureElement } from '../../../chart-spec/export/capture'

const PIECES = [
  '.wb-dashboard-description',
  '.wb-dashboard-flow > .field-hint',
  '.wb-dashboard-filters',
  '.wb-dashboard-drill',
  '.wb-dashboard-empty',
  '.wb-dashboard-section-head',
  '.wb-dashboard-section-rule',
  '.wb-dashboard-card',
].join(',')

const STRIP = ['data-editing', 'data-filter-config', 'data-active', 'data-drop', 'data-open', 'data-dragging']

/** The band above the board that names it: a file passed around has no page title to sit under. */
const TITLE_BAND = 56

/** The board as a canvas, at twice the page's resolution where the board is small enough. */
export async function captureBoard(element: HTMLElement, title = ''): Promise<HTMLCanvasElement | null> {
  const origin = element.getBoundingClientRect()
  const found = [...element.querySelectorAll<HTMLElement>(PIECES)]
  // A piece inside another piece is drawn by its parent; anything the export hides is skipped.
  const pieces = found.filter(
    (one) => !found.some((other) => other !== one && other.contains(one)) && !one.closest(BOARD_HIDDEN),
  )
  const width = Math.ceil(element.scrollWidth || origin.width)
  // The picture ends where the content does, not where a tall window happens to end.
  const bottom = pieces.reduce((low, one) => {
    const rect = one.getBoundingClientRect()
    return rect.height > 0 ? Math.max(low, rect.bottom - origin.top + element.scrollTop) : low
  }, 0)
  const band = title ? TITLE_BAND : 0
  const height = Math.ceil(Math.min(element.scrollHeight || origin.height, bottom + 24)) + band
  if (width < 1 || height <= band) return null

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

  if (title) {
    // The name starts where the content does, so it lines up with the filter bar and the cards.
    const left = pieces.reduce(
      (low, one) => Math.min(low, one.getBoundingClientRect().left - origin.left + element.scrollLeft),
      Number.POSITIVE_INFINITY,
    )
    const x = Number.isFinite(left) ? Math.max(0, left) : 16
    const style = getComputedStyle(element)
    ctx.fillStyle = style.color || '#111827'
    ctx.font = `600 20px ${style.fontFamily || 'system-ui, -apple-system, "Segoe UI", sans-serif'}`
    ctx.textBaseline = 'middle'
    const room = width - x * 2
    let text = title
    while (text.length > 1 && ctx.measureText(text).width > room) text = text.slice(0, -1)
    ctx.fillText(text === title ? title : `${text.slice(0, -1)}…`, x, band / 2 + 4)
  }

  for (const piece of pieces) {
    const rect = piece.getBoundingClientRect()
    if (rect.width < 1 || rect.height < 1) continue
    const picture = await captureElement(piece, {
      hidden: BOARD_HIDDEN,
      hideCanvases: true,
      paintCanvases: true,
      clipCanvases: true,
      stripAttributes: STRIP,
      fitRect: true,
      transparent: true,
    })
    if (!picture) continue
    ctx.drawImage(
      picture,
      rect.left - origin.left + element.scrollLeft,
      rect.top - origin.top + element.scrollTop + band,
      rect.width,
      rect.height,
    )
  }
  return out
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
<style>body{margin:0;padding:24px;background:#f3f4f6;font:14px system-ui,-apple-system,"Segoe UI",sans-serif;color:#111827}img{display:block;max-width:100%;height:auto;background:#fff;border-radius:12px;box-shadow:0 1px 3px rgb(0 0 0 / 12%)}</style>
</head><body><img src="${image}" alt="${escapeHtml(title)}"></body></html>`
  download(new Blob([html], { type: 'text/html;charset=utf-8' }), name)
}

export function savePdf(board: HTMLCanvasElement, name: string, cssWidth: number): void {
  // The page follows the picture's own proportions: it may carry a title band and end before the
  // board's scroll height, so the board's size is not the picture's.
  const cssHeight = (cssWidth * board.height) / board.width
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
