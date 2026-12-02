import { useId } from 'react'
import { useI18n, type MessageKey } from '@console/i18n'
import type { Locale } from '@console/i18n/locales'
import { Field, Input } from '@console/components/ui'
import { languageEntry, languageValue, LocalizedContent } from '@console/components/LocalizedContent'
import { fieldDescription } from '../fields/fieldMetadata'

export function DatasetFieldContent({
  name, labels, description, descriptionLabel, value, defaultLocale, disabled, onLocale, onChange,
}: {
  name: string
  labels?: Record<string, string>
  description?: Record<string, string>
  descriptionLabel: MessageKey
  value: Locale
  defaultLocale: Locale
  disabled: boolean
  onLocale: (locale: Locale) => void
  onChange: (patch: { labels?: Record<string, string>; description?: Record<string, string> }) => void
}) {
  const { t } = useI18n()
  const descriptionId = useId()
  return <LocalizedContent value={value} defaultLocale={defaultLocale} onChange={onLocale}
    hint={t('contentLanguage.datasetHint')}
    written={(locale) => Boolean(languageValue(labels, locale).trim() || languageValue(description, locale).trim())}>
    <Field label={t('datasets.displayName')}>
      <Input disabled={disabled} lang={value} value={languageValue(labels, value)}
        placeholder={fieldDescription(labels, defaultLocale, value) || name}
        onChange={(event) => onChange({ labels: { ...labels, [languageEntry(labels, value)]: event.target.value } })} />
    </Field>
    <Field label={t(descriptionLabel)} htmlFor={descriptionId}>
      <textarea id={descriptionId} disabled={disabled} lang={value} className="text-area" rows={3}
        value={languageValue(description, value)} placeholder={fieldDescription(description, defaultLocale, value)}
        onChange={(event) => onChange({ description: { ...description, [languageEntry(description, value)]: event.target.value } })} />
    </Field>
  </LocalizedContent>
}
