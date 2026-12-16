import type { Locale } from '../i18n/locales'

const tags: Record<Locale, string> = { en: 'en-US', zh: 'zh-CN' }

// Formatters are locale-scoped and comparatively expensive to build, so each
// one is created once per locale and reused for the life of the tab.
const dateFormatters = new Map<Locale, Intl.DateTimeFormat>()
const dateTimeFormatters = new Map<Locale, Intl.DateTimeFormat>()
const relativeFormatters = new Map<Locale, Intl.RelativeTimeFormat>()

function cached<T>(store: Map<Locale, T>, locale: Locale, build: (tag: string) => T): T {
  const existing = store.get(locale)
  if (existing) return existing
  const created = build(tags[locale])
  store.set(locale, created)
  return created
}

export function formatDate(value: string | null, locale: Locale): string {
  if (!value) return '—'
  const formatter = cached(
    dateFormatters,
    locale,
    (tag) => new Intl.DateTimeFormat(tag, { month: 'short', day: 'numeric', year: 'numeric' }),
  )
  return formatter.format(new Date(value))
}

export function formatDateTime(value: string | null, locale: Locale): string {
  if (!value) return '—'
  const formatter = cached(
    dateTimeFormatters,
    locale,
    (tag) =>
      new Intl.DateTimeFormat(tag, {
        month: 'short',
        day: 'numeric',
        year: 'numeric',
        hour: 'numeric',
        minute: '2-digit',
      }),
  )
  return formatter.format(new Date(value))
}

const units: [Intl.RelativeTimeFormatUnit, number][] = [
  ['year', 60 * 60 * 24 * 365],
  ['month', 60 * 60 * 24 * 30],
  ['day', 60 * 60 * 24],
  ['hour', 60 * 60],
  ['minute', 60],
]

/** Returns null when the timestamp is under a minute old; the caller owns that wording. */
export function relativeTime(value: string, locale: Locale): string | null {
  const seconds = Math.round((new Date(value).getTime() - Date.now()) / 1000)
  const formatter = cached(
    relativeFormatters,
    locale,
    (tag) => new Intl.RelativeTimeFormat(tag, { numeric: 'auto' }),
  )
  for (const [unit, size] of units) {
    if (Math.abs(seconds) >= size) {
      return formatter.format(Math.round(seconds / size), unit)
    }
  }
  return null
}

export function resourceLabel({ name, slug }: { name: string; slug?: string }) {
  if (!name && slug) return slug
  return slug && slug !== name ? name + ' · ' + slug : name
}

export function initials(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean)
  if (parts.length === 0) return '?'
  if (parts.length === 1) return parts[0].slice(0, 2).toUpperCase()
  return `${parts[0][0]}${parts[parts.length - 1][0]}`.toUpperCase()
}

// Deterministic palette slot (1-5) so an account keeps the same avatar across sessions.
export function avatarTone(seed: string): number {
  let hash = 0
  for (let i = 0; i < seed.length; i += 1) {
    hash = (hash * 31 + seed.charCodeAt(i)) % 100_003
  }
  return (hash % 5) + 1
}
