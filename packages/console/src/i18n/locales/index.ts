import { en } from './en'
import { zh } from './zh'

/**
 * Language registry. Adding a language is one file plus one line here; the
 * `Locale` type, the picker and the catalogs all derive from this object. An
 * agent's content languages use the same set, so `server/internal/domain/agent.go`'s
 * ContentLocales (and the database's default-locale checks) must name it too.
 */
export const catalogs = {
  en: { name: 'English', messages: en },
  zh: { name: '中文', messages: zh },
} as const

export type Locale = keyof typeof catalogs

export const locales = Object.keys(catalogs) as Locale[]

export const defaultLocale: Locale = 'en'

export function isLocale(value: string | null | undefined): value is Locale {
  return typeof value === 'string' && value in catalogs
}

export { en, zh }
export type { MessageKey, MessageParams } from './en'
