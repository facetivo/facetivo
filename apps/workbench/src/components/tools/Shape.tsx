import { useState, type ReactNode } from 'react'
import { Pagination } from '@console/components/ui'
import { useI18n, type I18n } from '@console/i18n'

// What to draw for a tool that has no view of its own. The rule is shape, not tool name: an answer
// that is one list of records is a table, an answer that is a handful of fields is a short list of
// them, and anything deeper keeps the JSON it came in. A payload is not a document to read — it is
// evidence a reader asks for once — so nothing here guesses at meaning, it only stops a list of
// three datasets from being printed as four hundred lines of braces.

type Cell = string | number | boolean | null | undefined

const isRecord = (value: unknown): value is Record<string, unknown> =>
  value !== null && typeof value === 'object' && !Array.isArray(value)

const isCell = (value: unknown): value is Cell =>
  value === null || value === undefined || typeof value === 'string' || typeof value === 'number' ||
  typeof value === 'boolean'

/** The rows this payload is, when it is one: an array of records, under a name or on its own. */
export function shapeRows(result: Record<string, unknown>): { rows: Record<string, unknown>[]; label?: string } | null {
  const candidates: Array<[string, unknown]> = Object.entries(result)
  for (const [key, value] of candidates) {
    if (!Array.isArray(value) || value.length === 0) continue
    if (!value.every(isRecord)) continue
    // A payload that is one list beside one count is still that list; anything else is a record with
    // several parts, which the JSON says better.
    const others = candidates.filter(([other]) => other !== key)
    if (others.length > 0 && others.some(([, other]) => Array.isArray(other) && other.length > 0)) continue
    return { rows: value as Record<string, unknown>[], label: key }
  }
  return null
}

/**
 * The fields this payload is, when it reads as fields: a handful of keys, mostly plain values. One
 * nested object among them is a definition — `{ name, description, parameters }` — and it is worth
 * saying in three lines rather than in forty; several nested objects are a structure, and JSON is
 * the honest way to show a structure.
 */
export function shapeFields(result: Record<string, unknown>): Array<[string, Cell | { nested: unknown }]> | null {
  const entries = Object.entries(result)
  if (entries.length === 0 || entries.length > 8) return null
  const plain = entries.filter(([, value]) => isCell(value)).length
  if (plain < Math.ceil(entries.length / 2)) return null
  return entries.map(([key, value]) => [key, isCell(value) ? value as Cell : { nested: value }])
}

export function hasShape(result: Record<string, unknown>): boolean {
  if (Object.keys(result).length === 0) return false
  return shapeFields(result) !== null || shapeRows(result) !== null
}

function shown(value: Cell | { nested: unknown }, t: I18n['t']): string {
  if (typeof value === 'object' && value !== null) return brief(value.nested, t)
  if (value === null || value === undefined) return '—'
  if (typeof value === 'boolean') return t(value ? 'tools.yes' : 'tools.no')
  if (typeof value === 'number') return value.toLocaleString()
  return value
}

function brief(value: unknown, t: I18n['t']): string {
  if (Array.isArray(value)) return t('tools.items', { count: value.length })
  if (isRecord(value)) {
    const keys = Object.keys(value)
    return keys.length === 0 ? '{}' : `{${keys.slice(0, 3).join(', ')}${keys.length > 3 ? '…' : ''}}`
  }
  return shown(value as Cell, t)
}

// Five columns is what fits beside a sentence; a sixth would make the reader scroll a table whose
// point is that three rows can be taken in at a glance.
const MAX_COLUMNS = 5

export function ShapeView({ result, fallbackLabel }: { result: Record<string, unknown>; fallbackLabel: string }): ReactNode {
  const { t } = useI18n()
  const [page, setPage] = useState(1)
  const fields = shapeFields(result)
  if (fields) {
    return <dl className="tool-fields">
      {fields.map(([key, value]) => (
        <div className="tool-field" key={key}>
          <dt>{key}</dt>
          <dd data-empty={value === null || value === undefined ? true : undefined}
            data-nested={typeof value === 'object' && value !== null ? true : undefined}>{shown(value, t)}</dd>
        </div>
      ))}
    </dl>
  }

  const shaped = shapeRows(result)
  if (!shaped) return null
  const pageSize = 50
  const current = Math.min(page, Math.ceil(shaped.rows.length / pageSize))
  const from = (current - 1) * pageSize
  const columns = [...new Set(shaped.rows.flatMap((row) => Object.keys(row)))].slice(0, MAX_COLUMNS)
  return <div className="tool-shape">
    <div className="tool-shape-head">
      <span>{shaped.label ?? fallbackLabel}</span>
    </div>
    <div className="tool-grid-scroll" role="region" tabIndex={0} aria-label={shaped.label ?? fallbackLabel}>
      <table className="tool-grid">
        <thead>
          <tr>{columns.map((column) => <th key={column} scope="col"><span title={column}>{column}</span></th>)}</tr>
        </thead>
        <tbody>
          {shaped.rows.slice(from, from + pageSize).map((row, at) => (
            <tr key={at}>
              {columns.map((column) => {
                const value = row[column]
                return <td key={column} data-number={typeof value === 'number' ? true : undefined}>
                  <span title={typeof value === 'string' ? value : undefined}>{isCell(value) ? shown(value, t) : brief(value, t)}</span>
                </td>
              })}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
    <Pagination page={current} pageSize={pageSize} total={shaped.rows.length} onPageChange={setPage} />
  </div>
}
