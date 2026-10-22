// How a value coming back from a driver is written down, and the two places where there is no
// room to write all of it.

/** A blank is a blank rather than the word "null". */
export function cell(value: unknown): string {
  if (value === null || value === undefined) return ''
  if (typeof value === 'string') return value
  return String(value)
}

// An axis label is read at a glance and there is no room for it. A date arrives as a whole
// timestamp — the time is midnight when the column is a date, and the zone is the same for every
// point — so the part that never changes is dropped.
export function label(value: unknown): string {
  const text = cell(value)
  const stamp = /^(\d{4}-\d{2}-\d{2})[T ](\d{2}:\d{2})/.exec(text)
  if (!stamp) return text
  const midnight = stamp[2] === '00:00' && /^\d{4}-\d{2}-\d{2}[T ]00:00(:00)?(\.0+)?Z?$/.test(text)
  return midnight ? stamp[1] : `${stamp[1]} ${stamp[2]}`
}

/** A big number is shortened rather than wrapped. */
export function tick(value: number): string {
  const size = Math.abs(value)
  if (size >= 1_000_000) return `${(value / 1_000_000).toFixed(size >= 10_000_000 ? 0 : 1)}M`
  if (size >= 10_000) return `${(value / 1_000).toFixed(0)}k`
  if (Number.isInteger(value)) return String(value)
  return value.toFixed(size >= 100 ? 0 : 1)
}
