import type { ChannelSchedule } from '@console/types'

export type Frequency = 'daily' | 'weekly' | 'monthly' | 'once' | 'cron'
export interface ScheduleDraft {
  frequency: Frequency
  timezone: string
  time: string
  days: number[]
  dayOfMonth: string
  localRunAt: string
  occurrence: number
  cron: string
}

function civilParts(timezone: string, instant: Date): string {
  const parts = new Intl.DateTimeFormat('en-CA', {
    timeZone: timezone, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23',
  }).formatToParts(instant)
  const values = Object.fromEntries(parts.map(({ type, value }) => [type, value]))
  return `${values.year}-${values.month}-${values.day}T${values.hour}:${values.minute}`
}

// Resolve wall time explicitly. Its possible UTC offsets come from either side of a DST change.
export function civilInstants(value: string, timezone: string): string[] {
  const wall = Date.parse(`${value}:00Z`)
  if (!Number.isFinite(wall)) return []
  try {
    const offsets = new Set([-36, -12, 0, 12, 36].map((hours) => {
      const sample = wall + hours * 3600000
      return Date.parse(`${civilParts(timezone, new Date(sample))}:00Z`) - sample
    }))
    return [...offsets].map((offset) => new Date(wall - offset))
      .filter((instant) => civilParts(timezone, instant) === value)
      .sort((a, b) => a.getTime() - b.getTime()).map((instant) => instant.toISOString())
  } catch {
    return []
  }
}

export function scheduleDraft(schedule?: ChannelSchedule): ScheduleDraft {
  const timezone = schedule?.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
  const cron = schedule?.cron ?? '0 9 * * *'
  const [minute, hour, day, month, weekday] = cron.trim().split(/\s+/)
  const validTime = /^\d{1,2}$/.test(minute) && Number(minute) < 60 && /^\d{1,2}$/.test(hour) && Number(hour) < 24
  let frequency: Frequency = 'cron'
  let days = [1]
  let dayOfMonth = '1'
  let localRunAt = ''
  let occurrence = 0
  if (schedule?.mode === 'once') {
    frequency = 'once'
    if (schedule.runAt) {
      try {
        localRunAt = civilParts(timezone, new Date(schedule.runAt))
        occurrence = Math.max(0, civilInstants(localRunAt, timezone).findIndex((value) => Date.parse(value) === Date.parse(schedule.runAt!)))
      } catch { /* The invalid stored value must be fixed before saving. */ }
    }
  } else if (validTime && month === '*' && cron.trim().split(/\s+/).length === 5) {
    if (day === '*' && weekday === '*') frequency = 'daily'
    else if (day === '*' && /^[0-7](,[0-7])*$/.test(weekday)) {
      frequency = 'weekly'
      days = [...new Set(weekday.split(',').map((value) => Number(value) % 7))]
    } else if (/^\d{1,2}$/.test(day) && Number(day) >= 1 && Number(day) <= 31 && weekday === '*') {
      frequency = 'monthly'
      dayOfMonth = String(Number(day))
    }
  }
  return { frequency, timezone, time: validTime ? `${hour.padStart(2, '0')}:${minute.padStart(2, '0')}` : '09:00', days, dayOfMonth, localRunAt, occurrence, cron }
}

export function toSchedule(draft: ScheduleDraft): ChannelSchedule | undefined {
  const timezone = draft.timezone.trim()
  if (!timezone) return undefined
  if (draft.frequency === 'once') {
    const runAt = civilInstants(draft.localRunAt, timezone)[draft.occurrence]
    return runAt ? { mode: 'once', timezone, runAt } : undefined
  }
  if (draft.frequency === 'cron') return draft.cron.trim() ? { mode: 'cron', timezone, cron: draft.cron.trim() } : undefined
  const [hour, minute] = draft.time.split(':').map(Number)
  if (!draft.time || !Number.isInteger(hour) || !Number.isInteger(minute) || hour > 23 || minute > 59) return undefined
  if (draft.frequency === 'weekly' && !draft.days.length) return undefined
  const dates = draft.frequency === 'monthly' ? draft.dayOfMonth : '*'
  const days = draft.frequency === 'weekly' ? [...draft.days].sort().join(',') : '*'
  return { mode: 'cron', cron: `${minute} ${hour} ${dates} * ${days}`, timezone }
}
