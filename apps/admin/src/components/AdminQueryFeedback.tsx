import { Button, Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'

export function AdminLoading() {
  const { t } = useI18n()
  return <div className="panel-loading" role="status" aria-label={t('workbench.resourcesWait')}><Spinner /></div>
}

export function AdminLoadError({ error, retry, retrying }: { error: unknown; retry: () => void; retrying?: boolean }) {
  const { t, errorText } = useI18n()
  return <div className="admin-query-feedback">
    <p className="field-error" role="alert">{errorText(error)}</p>
    <Button size="sm" type="button" loading={retrying} onClick={retry}>{t('common.retry')}</Button>
  </div>
}
