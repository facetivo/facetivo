export const locales = ['en', 'zh'] as const

export type Locale = (typeof locales)[number]

export const localeNames: Record<Locale, string> = {
  en: 'English',
  zh: '中文',
}

export function isLocale(value: string | null | undefined): value is Locale {
  return value === 'en' || value === 'zh'
}
