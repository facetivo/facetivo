import type { MessageKey } from '@console/i18n'
import type { DashboardFilter } from '@console/types'

export const days = ['1', '2', '3', '4', '5', '6', '7'] as const
export const dayNames: Record<string, MessageKey> = {
  1: 'dashboards.dayMon', 2: 'dashboards.dayTue', 3: 'dashboards.dayWed', 4: 'dashboards.dayThu',
  5: 'dashboards.dayFri', 6: 'dashboards.daySat', 7: 'dashboards.daySun',
}
export const weekdays = days.slice(0, 5)
export const weekend = days.slice(5)
export const units = { h: 'dashboards.recentHours', d: 'dashboards.recentDays', w: 'dashboards.recentWeeks',
  m: 'dashboards.recentMonths', q: 'dashboards.recentQuarters', y: 'dashboards.recentYears' } as const
export type TimeUnit = keyof typeof units
export const unitLimit: Record<TimeUnit, number> = { h: 10000, d: 10000, w: 10000, m: 1200, q: 400, y: 100 }

export function validDays(value: unknown): value is string[] {
  return Array.isArray(value) && value.length > 0 && value.length <= 7 && value.length === new Set(value).size &&
    value.every((one) => typeof one === 'string' && /^[1-7]$/.test(one))
}

export function parseSpan(span: string) {
  const match = /^(.*)([hdwmqy])$/.exec(span)
  if (!match) return
  const unit = match[2] as TimeUnit
  return { count: match[1], unit, valid: /^[1-9]\d*$/.test(match[1]) && +match[1] <= unitLimit[unit] }
}

export function calendarDay(at: Date): string {
  const month = String(at.getMonth() + 1).padStart(2, '0')
  const date = String(at.getDate()).padStart(2, '0')
  return `${at.getFullYear()}-${month}-${date}`
}

export const presets = {
  today: 'dashboards.defaultToday', yesterday: 'dashboards.defaultYesterday',
  last7d: 'dashboards.defaultLast7', last14d: 'dashboards.default14', last30d: 'dashboards.defaultLast30', last90d: 'dashboards.default90',
  wtd: 'dashboards.defaultWtd', mtd: 'dashboards.defaultMtd', qtd: 'dashboards.defaultQtd', ytd: 'dashboards.defaultYtd',
  previousWeek: 'dashboards.previousWeek', previousMonth: 'dashboards.previousMonth',
  previousQuarter: 'dashboards.previousQuarter', previousYear: 'dashboards.previousYear',
} as const

/** Board filters include both picked days. Build month windows back from the exclusive end
 * in calendar units. Local midnights stay local across a daylight-saving change. */
export function resolveRange(rule: DashboardFilter['default'], now = new Date(), weekStart = '1'): [string, string] | null {
  if (Array.isArray(rule) && rule.length >= 2) return [rule[0], rule[1]]
  if (!rule || typeof rule !== 'string') return null
  const year = now.getFullYear()
  const month = now.getMonth()
  const offset = (n: number) => calendarDay(new Date(year, month, now.getDate() + n))
  const end = offset(0)
  if (rule === 'today') return [end, end]
  if (rule === 'yesterday') return [offset(-1), offset(-1)]
  if (rule === 'wtd' || rule === 'previousWeek') {
    const first = /^[1-7]$/.test(weekStart) ? Number(weekStart) : 1
    const start = -((now.getDay() + 7 - first) % 7)
    return rule === 'wtd' ? [offset(start), end] : [offset(start - 7), offset(start - 1)]
  }
  const quarter = month - month % 3
  if (rule === 'mtd') return [calendarDay(new Date(year, month, 1)), end]
  if (rule === 'qtd') return [calendarDay(new Date(year, quarter, 1)), end]
  if (rule === 'ytd') return [calendarDay(new Date(year, 0, 1)), end]
  const previous = (start: number, size: number): [string, string] =>
    [calendarDay(new Date(year, start - size, 1)), calendarDay(new Date(year, start, 0))]
  if (rule === 'previousMonth') return previous(month, 1)
  if (rule === 'previousQuarter') return previous(quarter, 3)
  if (rule === 'previousYear') return previous(0, 12)
  const span = rule.startsWith('last') && parseSpan(rule.slice(4))
  if (!span || !span.valid) return null
  const count = Number(span.count)
  if (span.unit === 'h') {
    const local = (at: Date) => calendarDay(at) + 'T' + at.toTimeString().slice(0, 8)
    return [local(new Date(now.getTime() - count * 3_600_000)), local(now)]
  }
  if (span.unit === 'd' || span.unit === 'w') return [offset(1 - count * (span.unit === 'd' ? 1 : 7)), end]
  const tomorrow = new Date(year, month, now.getDate() + 1)
  const target = tomorrow.getMonth() - count * ({ m: 1, q: 3, y: 12 }[span.unit])
  const last = new Date(tomorrow.getFullYear(), target + 1, 0).getDate()
  return [calendarDay(new Date(tomorrow.getFullYear(), target, Math.min(last, tomorrow.getDate()))), end]
}

export function isCalendarWeek(rule?: string) {
  return rule === 'previousWeek' || rule === 'wtd'
}

/** A link or a restored analysis can carry an older, fixed pair of dates.
 * Only call that pair this/last week if it matches the active calendar. */
export function matchingWeekRule(rule: string | undefined, values: string[], weekStart?: string, now = new Date()) {
  if (!isCalendarWeek(rule)) return rule
  const range = resolveRange(rule, now, weekStart)
  return range && range[0] === values[0] && range[1] === values[1] ? rule : undefined
}

export function dateValues(range: string[] | null, selectedDays: readonly string[] = []) {
  const [from = '', to = ''] = range ?? []
  const subset = validDays(selectedDays) && selectedDays.length !== 7 ? [...selectedDays].sort() : []
  return from || to || subset.length ? [from, to, ...subset] : []
}
