// One board, as one file: an image, a PDF or a self-contained HTML page. The page is drawn from its
// own DOM, with the board's canvases painted over that layer.

import { BOARD_HIDDEN, captureElement } from '../../chart-spec/capture'

/** The board as a canvas, at twice the page's resolution where the board is small enough. */
export function captureBoard(element: HTMLElement): Promise<HTMLCanvasElement | null> {
  return captureElement(element, {
    hidden: BOARD_HIDDEN,
    hideCanvases: true,
    paintCanvases: true,
    clipCanvases: true,
    stripAttributes: ['data-editing', 'data-filter-config', 'data-active', 'data-drop', 'data-open'],
  })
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
