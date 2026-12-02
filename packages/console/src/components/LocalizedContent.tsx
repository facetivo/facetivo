import { useId, useState, type ReactNode, type RefObject } from 'react'
import { useI18n } from '@console/i18n'
import { catalogs, locales, type Locale } from '@console/i18n/locales'
import { Field, Input, Tabs } from './ui'

export type LocalizedValue = string | Record<string, string>

export function languageEntry(values: Record<string, string> | undefined, locale: Locale): string {
  return Object.keys(values ?? {}).find((key) => key.toLowerCase() === locale) ?? locale
}

export function languageValue(value: LocalizedValue | undefined, locale: Locale): string {
  return typeof value === 'string' ? value : value?.[languageEntry(value, locale)] ?? ''
}

export function setLanguageValue(value: LocalizedValue | undefined, locale: Locale, text: string): LocalizedValue {
  const entries = typeof value === 'string' ? Object.fromEntries(locales.map((language) => [language, value])) : (value ?? {})
  if (text === languageValue(value, locale)) return value ?? ''
  return { ...entries, [languageEntry(entries, locale)]: text }
}

export function trimLocalizedValue(value: LocalizedValue | undefined): LocalizedValue | undefined {
  if (typeof value === 'string') return value.trim() || undefined
  const entries = Object.entries(value ?? {}).flatMap(([key, text]) => text.trim() ? [[key, text.trim()]] : [])
  return entries.length ? Object.fromEntries(entries) : undefined
}

export function LocalizedContent({
  value, onChange, written, defaultLocale, hint, aside, label, children,
}: {
  value: Locale
  onChange: (locale: Locale) => void
  written: (locale: Locale) => boolean
  defaultLocale?: Locale
  hint?: string
  aside?: ReactNode
  label?: string
  children: ReactNode
}) {
  const { t } = useI18n()
  const id = useId()
  return <div className="localized-content">
    <div className="localized-content-toolbar">
      {label ? null : <span className="localized-content-label">{t('contentLanguage.label')}</span>}
      <Tabs value={value} onChange={onChange} label={label ?? t('contentLanguage.label')} id={id}
        className="localized-content-tabs" items={locales.map((locale) => ({
          value: locale,
          label: catalogs[locale].name,
          detail: <>
            {locale === defaultLocale ? <span className="localized-content-default">{t('contentLanguage.default')}</span> : null}
            {written(locale) ? <span className="localized-content-filled" role="img" aria-label={t('contentLanguage.filled')} title={t('contentLanguage.filled')} /> : null}
          </>,
        }))} />
      {aside}
    </div>
    {locales.map((locale) => <div key={locale} className="localized-content-fields"
      role="tabpanel" id={`${id}-panel-${locale}`} aria-labelledby={`${id}-tab-${locale}`} hidden={locale !== value}>
      {locale === value ? <>
        {hint ? <p className="localized-content-hint">{hint}</p> : null}
        {children}
      </> : null}
    </div>)}
  </div>
}

export function LocalizedTextField({
  value, onChange, label, placeholder, hint, maxLength, inputRef,
}: {
  value: LocalizedValue | undefined
  onChange: (value: LocalizedValue) => void
  label: string
  placeholder?: (locale: Locale) => string
  hint?: string
  maxLength?: number
  inputRef?: RefObject<HTMLInputElement | null>
}) {
  const { locale } = useI18n()
  const [language, setLanguage] = useState(locale)
  return <LocalizedContent value={language} onChange={setLanguage} label={label} hint={hint}
    written={(one) => Boolean(languageValue(value, one).trim())}>
    <Field label={label}>
      <Input ref={inputRef} value={languageValue(value, language)} placeholder={placeholder?.(language)}
        onFocus={inputRef ? (event) => event.currentTarget.select() : undefined}
        lang={language} maxLength={maxLength} onChange={(event) => onChange(setLanguageValue(value, language, event.target.value))} />
    </Field>
  </LocalizedContent>
}
