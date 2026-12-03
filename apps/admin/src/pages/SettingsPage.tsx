import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, Card, Field, InfoTip, Select, Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { catalogs, isLocale, locales, type Locale } from '@console/i18n/locales'
import { ApiError, adminApi } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { contentLanguageKey } from '@console/state/contentLanguage'
import type { ContentLanguageReview as Review } from '@console/types'
import { ContentLanguageReview } from './ContentLanguageReview'

export function SettingsPage() {
  const { t, errorText } = useI18n()
  const { can } = useAuth()
  const canUpdate = can('platform:settings:update')
  const client = useQueryClient()
  const setting = useQuery({ queryKey: contentLanguageKey, queryFn: adminApi.contentLanguage, enabled: canUpdate })
  const [selection, setSelection] = useState<Locale>()
  const [reviewed, setReviewed] = useState<{ version: number; report: Review }>()
  const [saved, setSaved] = useState(false)

  const review = useMutation({
    mutationFn: ({ locale }: { locale: Locale; version: number }) => adminApi.reviewContentLanguage(locale),
    onSuccess: (report, { version }) => setReviewed({ version, report }),
  })
  const save = useMutation({
    mutationFn: adminApi.setContentLanguage,
    onSuccess: ({ setting, ...report }) => {
      client.setQueryData(contentLanguageKey, setting)
      if (report.total) {
        setReviewed({ version: setting.version, report })
        return
      }
      setSelection(undefined)
      setReviewed(undefined)
      setSaved(true)
      void client.invalidateQueries({ queryKey: ['roles'] })
      void client.invalidateQueries({ queryKey: ['datasets'] })
      void client.invalidateQueries({ queryKey: ['dataset'] })
    },
    onError: (error) => {
      if (error instanceof ApiError && error.status === 409) {
        setReviewed(undefined)
        void setting.refetch()
      }
    },
  })

  if (!canUpdate) return <p role="alert">{t('error.forbidden')}</p>

  const current = setting.data
  const language = selection ?? current?.locale ?? ''
  const changed = isLocale(language) && language !== current?.locale
  const busy = review.isPending || save.isPending
  const report = reviewed?.version === current?.version ? reviewed?.report : undefined
  const operationError = review.error ?? save.error

  return <Card className="panel">
    <form className="form-stack" onSubmit={(event) => event.preventDefault()}>
      <div className="panel-header">
        <div className="heading-with-info">
          <h2 className="panel-title">{t('contentLanguage.defaultLanguage')}</h2>
          <InfoTip label={t('contentLanguage.defaultLanguage')}>{t('contentLanguage.defaultLanguageHint')}</InfoTip>
        </div>
      </div>
      {setting.isPending ? <Spinner /> : null}
      {setting.isError && !current ? <div>
        <p role="alert" className="field-error">{errorText(setting.error)}</p>
        <Button type="button" size="sm" onClick={() => void setting.refetch()}>{t('common.retry')}</Button>
      </div> : null}
      {current ? <>
        {!current.locale ? <p className="muted">{t('contentLanguage.inactive')}</p> : null}
        <div className="content-language-choice">
          <Field label={t('contentLanguage.languageChoice')} htmlFor="platform-content-language">
            <Select id="platform-content-language" value={language} disabled={busy} onChange={(event) => {
              const next = event.currentTarget.value
              if (!isLocale(next)) return
              setSelection(next)
              setReviewed(undefined)
              setSaved(false)
              review.reset()
              save.reset()
            }}>
              <option value="" disabled>{t('contentLanguage.chooseLanguage')}</option>
              {locales.map((locale) => <option key={locale} value={locale} lang={locale}>{catalogs[locale].name}</option>)}
            </Select>
          </Field>
        </div>
        {changed ? <div className="content-language-actions">
          <Button type="button" disabled={busy} onClick={() => {
            if (!isLocale(language)) return
            save.reset()
            review.mutate({ locale: language, version: current.version })
          }}>{t(report ? 'contentLanguage.reviewAgain' : 'contentLanguage.review')}</Button>
          <Button type="button" variant="primary"
            disabled={busy || review.isError || report?.total !== 0}
            onClick={() => save.mutate({ locale: language, version: current.version })}>{t('common.saveChanges')}</Button>
        </div> : null}
        {busy ? <Spinner /> : null}
        {saved ? <p className="muted" role="status">{t('common.saved')}</p> : null}
        {operationError ? <p className="field-error" role="alert">{errorText(operationError)}</p> : null}
        {report?.total === 0 && !operationError ? <p className="muted" role="status">{t('contentLanguage.reviewPassed')}</p> : null}
        {report?.total && isLocale(language) ? <ContentLanguageReview report={report} language={language} /> : null}
      </> : null}
    </form>
  </Card>
}
