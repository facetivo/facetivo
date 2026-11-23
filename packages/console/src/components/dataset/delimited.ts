/**
 * Reading a table out of text a person already has: a CSV file they exported, or a block copied from a
 * spreadsheet.
 *
 * All of it happens in the browser: the platform stores rows either way, and the server still checks
 * every value against the column that owns it. Parsing here only means nobody has to retype a mapping.
 */

/** Column kinds a cell may be authored as, the same four the server accepts. */
export type CellType = 'text' | 'number' | 'boolean' | 'date' | 'instant'

/** decodeText reads bytes as UTF-8, falling back to GBK when the result is full of replacement chars. */
export function decodeText(bytes: ArrayBuffer): string {
  const utf8 = new TextDecoder('utf-8').decode(bytes)
  if (!utf8.includes('\uFFFD')) return utf8
  try {
    return new TextDecoder('gbk').decode(bytes)
  } catch {
    // A browser without the GBK table keeps the UTF-8 reading; the rows will show as broken text,
    // which is visible enough to act on.
    return utf8
  }
}

/**
 * parseTable splits delimited text into rows of cells.
 *
 * Quotes are honoured because a spreadsheet writes them whenever a cell holds the delimiter, a quote
 * or a newline — a mapping whose label contains a comma is ordinary, not an edge case.
 */
export function parseTable(text: string, delimiter?: string): string[][] {
  const clean = text.replace(/^\uFEFF/, '')
  const separator = delimiter ?? detectDelimiter(clean)
  const rows: string[][] = []
  let row: string[] = []
  let cell = ''
  let quoted = false
  for (let i = 0; i < clean.length; i += 1) {
    const char = clean[i]
    if (quoted) {
      if (char === '"') {
        if (clean[i + 1] === '"') {
          cell += '"'
          i += 1
        } else {
          quoted = false
        }
      } else {
        cell += char
      }
      continue
    }
    if (char === '"' && cell === '') {
      quoted = true
    } else if (char === separator) {
      row.push(cell)
      cell = ''
    } else if (char === '\n' || char === '\r') {
      if (char === '\r' && clean[i + 1] === '\n') i += 1
      row.push(cell)
      rows.push(row)
      row = []
      cell = ''
    } else {
      cell += char
    }
  }
  if (cell !== '' || row.length > 0) {
    row.push(cell)
    rows.push(row)
  }
  // A trailing newline is how files end, not a row of one empty cell.
  return rows.filter((line) => !(line.length === 1 && line[0] === ''))
}

/** detectDelimiter picks the separator the first line uses most: a tab from a spreadsheet, else a comma. */
export function detectDelimiter(text: string): string {
  const firstLine = text.split(/\r?\n/).find((line) => line.trim() !== '') ?? ''
  const counts = [',', '\t', ';', '|'].map((candidate) => ({
    candidate,
    count: firstLine.split(candidate).length - 1,
  }))
  counts.sort((a, b) => b.count - a.count)
  return counts[0].count > 0 ? counts[0].candidate : ','
}

/** inferType reads a column's kind from the values a person brought, so the form can propose columns. */
export function inferType(values: string[]): CellType {
  const present = values.map((value) => value.trim()).filter((value) => value !== '')
  if (present.length === 0) return 'text'
  if (present.every((value) => value === 'true' || value === 'false')) return 'boolean'
  if (present.every((value) => Number.isFinite(Number(value)))) return 'number'
  if (present.every((value) => /^\d{4}-\d{2}-\d{2}$/.test(value))) return 'date'
  if (present.every((value) => /^\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}/.test(value))) return 'instant'
  return 'text'
}

/**
 * coerceCell turns what was written into what the column holds. An empty cell is NULL: an absent
 * value and an empty one are different answers to most questions.
 */
export function coerceCell(type: string, text: string): unknown {
  if (text === '') return null
  if (type === 'number') {
    const value = Number(text)
    return Number.isFinite(value) ? value : text
  }
  if (type === 'boolean') {
    if (text === 'true') return true
    if (text === 'false') return false
    return text
  }
  return text
}
