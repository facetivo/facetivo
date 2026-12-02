export function queryCellText(value: unknown): string {
  if (value == null) return ''
  return typeof value === 'object' ? JSON.stringify(value) : String(value)
}

/**
 * A table as a file the reader can keep.
 *
 * The bytes are built here and handed to the browser as a download: nothing is stored, nothing is
 * fetched again, and the numbers are exactly the ones on screen. Excel needs the BOM to read UTF-8,
 * which is the only reason it is there.
 */
export function downloadCsv(name: string, columns: string[], rows: unknown[][]): void {
  const cell = (value: unknown): string => {
    const text = queryCellText(value)
    return /[",\n\r]/.test(text) ? `"${text.replace(/"/g, '""')}"` : text
  }
  const lines = [columns.map(cell).join(','), ...rows.map((row) => columns.map((_, index) => cell(row[index])).join(','))]
  const blob = new Blob([`\uFEFF${lines.join('\r\n')}\r\n`], { type: 'text/csv;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = fileName(name)
  document.body.appendChild(link)
  link.click()
  link.remove()
  // The blob is only alive while the download is being started; releasing it later is safe.
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

function fileName(name: string): string {
  // Local time, because the person reading the file is in local time.
  const now = new Date()
  const pad = (value: number) => String(value).padStart(2, '0')
  const stamp = `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}-${pad(now.getHours())}${pad(now.getMinutes())}`
  const base = name.trim().replace(/[^\w\u4e00-\u9fa5-]+/g, '-').replace(/^-+|-+$/g, '') || 'result'
  return `${base}-${stamp}.csv`
}
