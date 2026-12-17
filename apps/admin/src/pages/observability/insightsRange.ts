import type { I18n } from '@console/i18n'
import type { MessageKey } from '@console/i18n/locales'
import { actions, pages } from '@console/lib/analyticsCatalog'
import type { DailyUsage, UsageScope, UsageWindow } from '@console/types'

export const INSIGHTS_RANGES = [1, 7, 30, 90] as const
export const MAX_STEPS = 8
const vocabulary = new Set<string>([...pages, ...actions])

export function stepLabel(t: I18n['t'], step: string) {
  return vocabulary.has(step) ? t(`journey.step.${step}` as MessageKey) : t('journey.step.other')
}

export function duration(ms: number | null | undefined, locale: string) {
  if (ms == null) return '—'
  const unit = ms < 1000 ? 'millisecond' : ms < 60_000 ? 'second' : ms < 3600_000 ? 'minute' : 'hour'
  return new Intl.NumberFormat(locale, { style: 'unit', unit, unitDisplay: 'short', maximumFractionDigits: 1 })
    .format(ms / { millisecond: 1, second: 1000, minute: 60_000, hour: 3600_000 }[unit])
}

export function localDay(date: Date) {
  return [date.getFullYear(), String(date.getMonth() + 1).padStart(2, '0'), String(date.getDate()).padStart(2, '0')].join('-')
}

export function moveDays(day: Date, count: number) {
  return new Date(day.getFullYear(), day.getMonth(), day.getDate() + count)
}

// Keep the same upper bound for every link in a drill-down. Use calendar days
// in the browser's zone, even when the intervening Sunday has 23 or 25 hours.
export function activityRange(params: URLSearchParams, now: string) {
  const days = INSIGHTS_RANGES.find(d => String(d) === params.get('days')) ?? 7
  const stamp = params.get('at') ?? ''
  const at = Number.isFinite(Date.parse(stamp)) && Date.parse(stamp) <= Date.parse(now) ? new Date(stamp) : new Date(now)
  const date = params.get('date') ?? ''
  const picked = new Date(date + 'T00:00:00')
  const single = localDay(picked) === date && picked < at && picked >= moveDays(at, -89)
  const from = single ? picked : moveDays(at, 1 - days)
  const to = single && moveDays(picked, 1) < at ? moveDays(picked, 1) : at
  const tz = Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
  const period: UsageWindow = { from: from.toISOString(), to: to.toISOString(), tz }
  return { days, at: at.toISOString(), date: single ? date : '', period }
}

export function fillDays(period: UsageWindow, days: DailyUsage[]) {
  const byDate = new Map(days.map(d => [d.date, d]))
  const result: DailyUsage[] = []
  for (let day = new Date(period.from); day < new Date(period.to); day = moveDays(day, 1)) {
    const date = localDay(day)
    result.push(byDate.get(date) ?? { date, views: 0, visits: 0, clicks: 0, people: 0 })
  }
  return result
}

export function pathScope(period: UsageWindow, params: URLSearchParams): UsageScope {
  const path = params.get('path') ?? ''
  const steps = path.split('>')
  if (steps.length > MAX_STEPS || steps.some(step => !vocabulary.has(step))) return period
  return { ...period, path, start: params.get('start') === 'true' || undefined, end: params.get('end') === 'true' || undefined }
}

export function queryLogURL({ from, to }: UsageWindow, failed = false, target?: string) {
  const params = new URLSearchParams({ from, to })
  if (failed) params.set('status', 'failed')
  if (target) params.set('target', target)
  return '/query-log?' + params
}
