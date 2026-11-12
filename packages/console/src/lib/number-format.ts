export interface NumberFormat {
  unit?: 'none' | 'short' | 'currency' | 'percent' | 'pp' | 'bytes' | 'duration' | 'scientific'
  currency?: string
  bytesMode?: 'binary' | 'decimal'
  decimals?: number
  fixedDecimals?: boolean
  sign?: 'auto' | 'always'
  /** The stored value is a fraction; convert units only in display strings, never chart data. */
  scale?: 'ratio' | 'percent'
  direction?: 'increaseGood' | 'decreaseGood'
}

export interface PanelNumberFormat extends NumberFormat {
  /** Display overrides for this panel's returned column keys; never measure definitions. */
  fields?: Record<string, NumberFormat>
}

export function panelNumberFormat(format: PanelNumberFormat | undefined, key?: string): NumberFormat | undefined {
  if (!format) return undefined
  if (key !== undefined && format.fields && Object.prototype.hasOwnProperty.call(format.fields, key)) return format.fields[key]
  const { fields: _fields, ...defaults } = format
  return defaults
}

/** Validate a column's display settings, refusing formulas and nested field maps. */
export function readNumberFormat(value: unknown): { format?: NumberFormat; problem?: string } {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return { problem: 'must be an object' }
  const raw = value as Record<string, unknown>
  const choices: Record<string, readonly string[]> = {
    unit: ['none', 'short', 'currency', 'percent', 'pp', 'bytes', 'duration', 'scientific'],
    bytesMode: ['binary', 'decimal'], sign: ['auto', 'always'], scale: ['ratio', 'percent'],
    direction: ['increaseGood', 'decreaseGood'],
  }
  for (const [key, one] of Object.entries(raw)) {
    if (Object.prototype.hasOwnProperty.call(choices, key)) {
      if (typeof one !== 'string' || !choices[key].includes(one)) return { problem: `invalid ${key}` }
    } else if (key === 'decimals') {
      if (typeof one !== 'number' || !Number.isInteger(one) || one < 0 || one > 6) return { problem: 'decimals must be a whole number from 0 to 6' }
    } else if (key === 'fixedDecimals') {
      if (typeof one !== 'boolean') return { problem: 'fixedDecimals must be a boolean' }
    } else if (key === 'currency') {
      if (typeof one !== 'string' || !/^[A-Z]{3}$/.test(one)) return { problem: 'currency must be a three-letter uppercase code' }
    } else return { problem: `unknown display setting ${key}` }
  }
  if (raw.scale !== undefined && raw.unit !== 'percent' && raw.unit !== 'pp') return { problem: 'scale is only valid for percent or pp' }
  return { format: { ...raw } as NumberFormat }
}

export function numberTone(value: unknown, format?: NumberFormat): 'good' | 'bad' | undefined {
  if (!format?.direction || value === null || value === undefined || value === '') return undefined
  const parsed = Number(value)
  if (!Number.isFinite(parsed) || parsed === 0) return undefined
  return (format.direction === 'increaseGood' ? parsed > 0 : parsed < 0) ? 'good' : 'bad'
}
