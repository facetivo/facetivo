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

export function numberTone(value: unknown, format?: NumberFormat): 'good' | 'bad' | undefined {
  if (!format?.direction || value === null || value === undefined || value === '') return undefined
  const parsed = Number(value)
  if (!Number.isFinite(parsed) || parsed === 0) return undefined
  return (format.direction === 'increaseGood' ? parsed > 0 : parsed < 0) ? 'good' : 'bad'
}
