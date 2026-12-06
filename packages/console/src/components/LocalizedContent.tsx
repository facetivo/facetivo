import { useEffect, useId, useRef, useState, type ReactNode, type RefObject } from 'react'
import { useI18n } from '@console/i18n'
import { catalogs, locales, type Locale, type MessageKey } from '@console/i18n/locales'
import { useContentLanguage } from '@console/state/contentLanguage'
import { Field, IconButton, InfoTip, Input, Menu, Tabs } from './ui'
import { PlusIcon, StarIcon } from './icons'

export type LocalizedValue = string | Record<string, string>

const languageMessages: Record<Locale, MessageKey> = {
  en: 'contentLanguage.english',
  zh: 'contentLanguage.chinese',
}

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

export function DefaultLanguageStar() {
  const { t } = useI18n()
  const label = t('contentLanguage.defaultLanguage')
  return <span className="localized-content-default" role="img" aria-label={label} title={label}>
    <StarIcon size={13} fill="currentColor" />
  </span>
}

export function LocalizedContent({
  primary, written, defaultLocale, hint, errorLocale, readOnly, selectedLanguage, onLanguageChange, heading, actions, children,
}: {
  primary: Locale
  written: (locale: Locale) => boolean
  defaultLocale?: Locale
  hint?: string
  errorLocale?: Locale
  readOnly?: boolean
  selectedLanguage?: Locale
  onLanguageChange?: (language: Locale) => void
  heading?: ReactNode
  actions?: ReactNode
  children: (locale: Locale) => ReactNode
}) {
  const { t } = useI18n()
  const id = useId()
  const toolbar = useRef<HTMLDivElement>(null)
  const [selection, setSelection] = useState<Locale>()
  const [added, setAdded] = useState<Locale[]>([])
  const available = (language: Locale) => language === primary || language === defaultLocale ||
    language === errorLocale || added.includes(language) || written(language)
  const languages = [primary, ...locales.filter((language) => language !== primary && available(language))]
  const requestedLanguage = onLanguageChange ? selectedLanguage : selection
  const language = requestedLanguage && languages.includes(requestedLanguage) ? requestedLanguage : primary
  const missing = readOnly ? [] : locales.filter((language) => !available(language))

  useEffect(() => {
    if (errorLocale && !onLanguageChange) setSelection(errorLocale)
  }, [errorLocale, onLanguageChange])

  function selectLanguage(next: Locale) {
    if (onLanguageChange) onLanguageChange(next)
    else {
      setSelection(next)
      if (next !== primary) setAdded((current) => current.includes(next) ? current : [...current, next])
    }
  }

  function addLanguage(next: Locale) {
    selectLanguage(next)
    requestAnimationFrame(() => toolbar.current?.querySelector<HTMLButtonElement>('[aria-selected="true"]')?.focus())
  }

  return <div className="localized-content">
    <div ref={toolbar} className="localized-content-toolbar">
      {heading}
      <Tabs id={id} value={language} onChange={selectLanguage} label={t('contentLanguage.label')}
        className="localized-content-tabs" items={languages.map((language) => ({
          value: language,
          label: catalogs[language].name,
          detail: language === defaultLocale ? <DefaultLanguageStar /> : undefined,
        }))} />
      {missing.length === 1 ? <IconButton type="button" className="localized-content-add"
        label={t('contentLanguage.addTranslation', { language: t(languageMessages[missing[0]]) })}
        onClick={() => addLanguage(missing[0])}><PlusIcon size={15} /></IconButton> : null}
      {missing.length > 1 ? <Menu label={t('contentLanguage.addLanguage')}
        trigger={<IconButton type="button" className="localized-content-add" label={t('contentLanguage.addLanguage')}><PlusIcon size={15} /></IconButton>}
        items={missing.map((language) => ({ label: catalogs[language].name, onSelect: () => addLanguage(language) }))} /> : null}
      {hint ? <InfoTip label={t('contentLanguage.label')}>{hint}</InfoTip> : null}
      {actions}
    </div>
    {languages.map((one) => <div key={one} className="localized-content-fields" role="tabpanel"
      id={`${id}-panel-${one}`} aria-labelledby={`${id}-tab-${one}`} hidden={one !== language}>
      {one === language ? children(one) : null}
    </div>)}
  </div>
}

export function LocalizedTextField({
  value, onChange, label, placeholder, hint, maxLength, inputRef, tabs = false,
}: {
  value: LocalizedValue | undefined
  onChange: (value: LocalizedValue) => void
  label: string
  placeholder?: (locale: Locale) => string
  hint?: string
  maxLength?: number
  inputRef?: RefObject<HTMLInputElement | null>
  tabs?: boolean
}) {
  const { locale, t } = useI18n()
  const platformLanguage = useContentLanguage()
  const id = useId()
  const primary = platformLanguage ?? locale
  const languages = [primary, ...locales.filter((language) => language !== primary)]
  const errorLocale = platformLanguage && !languageValue(value, platformLanguage).trim() && trimLocalizedValue(value)
    ? platformLanguage : undefined
  const renderInput = (language: Locale) => <Input ref={language === primary ? inputRef : undefined}
    value={languageValue(value, language)} placeholder={placeholder?.(language)}
    onFocus={inputRef ? (event) => event.currentTarget.select() : undefined}
    lang={language} maxLength={maxLength} onChange={(event) => onChange(setLanguageValue(value, language, event.target.value))} />
  if (tabs) return <div className="localized-text" role="group" aria-labelledby={id}>
    <span id={id} className="localized-text-label">{label}</span>
    <LocalizedContent primary={primary} defaultLocale={platformLanguage} hint={hint}
      written={(language) => Boolean(languageValue(value, language).trim())}>
      {(language) => <Field label={catalogs[language].name} hideLabel
        error={language === errorLocale ? t('contentLanguage.translationRequired') : undefined}>{renderInput(language)}</Field>}
    </LocalizedContent>
  </div>
  return <div className="localized-text" role="group" aria-labelledby={id} aria-describedby={hint ? `${id}-hint` : undefined}>
    <div className="heading-with-info">
      <span id={id} className="localized-text-label">{label}</span>
      {hint ? <InfoTip label={label} descriptionId={`${id}-hint`}>{hint}</InfoTip> : null}
    </div>
    <div className="localized-text-fields">
      {languages.map((language) => <Field key={language}
        error={language === errorLocale ? t('contentLanguage.translationRequired') : undefined}
        label={<span className="localized-text-language">{catalogs[language].name}
        {language === platformLanguage ? <DefaultLanguageStar /> : null}</span>}>
        {renderInput(language)}
      </Field>)}
    </div>
  </div>
}
