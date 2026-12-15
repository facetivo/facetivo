import type { DataType, DatasetColumn, PanelFilter } from '@console/types'
import type { I18n, MessageKey } from '@console/i18n'

/** Display the field's typed value without changing its wire representation. */
export function filterValueLabel(value: string, type: string | undefined, t: I18n['t']) {
  if (type !== 'boolean') return value
  return value === 'true' ? t('dashboards.filterTrue') : value === 'false' ? t('dashboards.filterFalse') : value
}

export const comparisons = {
  eq: { sql: '=', label: 'dashboards.opEq' },
  ne: { sql: '<>', label: 'dashboards.opNe' },
  gt: { sql: '>', label: 'dashboards.opGt' },
  gte: { sql: '>=', label: 'dashboards.opGte' },
  lt: { sql: '<', label: 'dashboards.opLt' },
  lte: { sql: '<=', label: 'dashboards.opLte' },
} as const satisfies Partial<Record<PanelFilter['op'], { sql: string; label: MessageKey }>>

export type Comparison = keyof typeof comparisons

export function comparisonsFor(type: DataType): Comparison[] {
  return type === 'text' || type === 'boolean' ? ['eq', 'ne'] : ['eq', 'ne', 'gt', 'gte', 'lt', 'lte']
}

// Encoded dates are compared with a calendar boundary. Both query paths convert it to the
// column's declared layout or epoch before routing the query.
export function comparisonType(column: DatasetColumn): DataType {
  if (column.temporal && (column.dataType === 'number' || column.dataType === 'text')) {
    const { unit, layout } = column.format
    if (unit || (typeof layout === 'string' && /15|03/.test(layout))) return 'datetime'
    if (layout) return 'date'
  }
  return column.dataType
}

function validDay(text: string) {
  if (!/^\d{4}-\d\d-\d\d$/.test(text)) return false
  const day = new Date(text)
  return Number.isFinite(day.valueOf()) && day.toISOString().slice(0, 10) === text
}

function time(value: string) {
  if (/^([01]\d|2[0-3]):[0-5]\d(:[0-5]\d(\.\d{1,9})?)?$/.test(value)) return value.length === 5 ? value + ':00' : value
}

/** Keep the original decimal digits. A JavaScript number would round large keys. */
export function comparisonValue(type: DataType, value: string) {
  if (!value || value.includes('\0')) return
  switch (type) {
    case 'text': return { value, sql: "'" + value.replaceAll("'", "''") + "'" }
    case 'number':
      if (/^-?\d+(\.\d+)?([eE][-+]?\d+)?$/.test(value) && Number.isFinite(Number(value))) return { value, sql: value }
      break
    case 'boolean':
      if (value === 'true' || value === 'false') return { value, sql: value.toUpperCase() }
      break
    case 'date':
      if (validDay(value)) return { value, sql: "DATE '" + value + "'" }
      break
    case 'time': {
      const clock = time(value)
      if (clock) return { value: clock, sql: "TIME '" + clock + "'" }
      break
    }
    case 'instant':
    case 'datetime': {
      const day = value.slice(0, 10)
      const clock = time(value.slice(11))
      if (validDay(day) && /[T ]/.test(value[10]) && clock) {
        const timestamp = day + ' ' + clock
        return { value: timestamp, sql: "TIMESTAMP '" + timestamp + "'" }
      }
    }
  }
}
