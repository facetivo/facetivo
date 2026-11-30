export type SQLDialect = 'postgresql' | 'mysql' | 'clickhouse' | 'starrocks' | 'doris' | 'dataset'

/** Locate top-level statement separators while preserving the exact source sent to the engine. */
export function statementAt(text: string, cursor: number, dialect: SQLDialect): { from: number; to: number } {
  const mysql = dialect === 'mysql' || dialect === 'starrocks' || dialect === 'doris'
  let from = 0
  let previous: { from: number; to: number } | undefined
  let blockDepth = 0
  let endQuote = ''
  let escaped = false
  let lineComment = false
  for (let at = 0; at < text.length; at++) {
    const char = text[at]
    const next = text[at + 1]
    if (lineComment) {
      lineComment = char !== '\n'
    } else if (blockDepth > 0) {
      if (char === '*' && next === '/') {
        blockDepth--
        at++
      } else if (char === '/' && next === '*' && dialect === 'postgresql') {
        blockDepth++
        at++
      }
    } else if (endQuote) {
      if (escaped && char === '\\') {
        at++
      } else if (text.startsWith(endQuote, at)) {
        at += endQuote.length - 1
        if (endQuote.length === 1 && text[at + 1] === char) at++
        else endQuote = ''
      }
    } else if ((char === '-' && next === '-' && (!mysql || /\s/.test(text[at + 2] ?? ' '))) ||
      (char === '#' && dialect !== 'postgresql' && dialect !== 'dataset')) {
      lineComment = true
    } else if (char === '/' && next === '*') {
      blockDepth++
      at++
    } else if (char === "'" || char === '"' || char === '`') {
      endQuote = char
      escaped = dialect !== 'dataset' && dialect !== 'postgresql' ||
        (char === "'" && /(?:^|[^\w$])e$/i.test(text.slice(Math.max(0, at - 2), at)))
    } else if (char === '$' && (dialect === 'postgresql' || dialect === 'clickhouse')) {
      const dollar = /^(?:\$\$|\$[a-z_]\w*\$)/i.exec(text.slice(at))?.[0]
      if (dollar && (at === 0 || !/[\w$]/.test(text[at - 1]))) {
        endQuote = dollar
        escaped = false
        at += dollar.length - 1
      }
    } else if (char === ';') {
      if (text.slice(from, at).trim()) {
        previous = { from, to: at + 1 }
        if (cursor <= at) return previous
      }
      from = at + 1
    }
  }
  return previous && !text.slice(from).trim() ? previous : { from, to: text.length }
}
