import { describe, expect, it } from 'vitest'
import { statementAt, type SQLDialect } from './statement'

function current(text: string, cursor: number, dialect: SQLDialect) {
  const { from, to } = statementAt(text, cursor, dialect)
  return text.slice(from, to).trim()
}

describe('Run current SQL statement', () => {
  it('preserves PostgreSQL bodies, escaped quotes and nested comments', () => {
    const first = "/* outside; /* inside; */ */ SELECT $body$a;b$body$, E'it\\'s; fine';"
    const text = first + 'SELECT 2;'
    expect(current(text, text.indexOf('a;b'), 'postgresql')).toBe(first)
    expect(current(text, first.length, 'postgresql')).toBe('SELECT 2;')
    expect(current(text, text.length, 'postgresql')).toBe('SELECT 2;')
  })

  it('keeps subtraction and dialect-specific quoting in the current statement', () => {
    const first = "SELECT 4--2, `semi;colon`, 'a;b';"
    const text = first + '\n# comment;\nSELECT 2;'
    expect(current(text, first.indexOf('4'), 'mysql')).toBe(first)
    expect(current(text, text.length, 'mysql')).toBe('# comment;\nSELECT 2;')
  })
})
