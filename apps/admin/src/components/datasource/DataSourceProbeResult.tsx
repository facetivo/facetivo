import { useI18n } from '@console/i18n'
import type { DataSourceProbe } from '@console/types'

export function DataSourceProbeResult({ pending, probe, error }: {
  pending?: boolean
  probe?: DataSourceProbe
  error?: string
}) {
  const { t } = useI18n()
  if (pending) return <p className="muted" role="status">{t('datasource.testing')}</p>
  if (probe?.ok) return <p className="probe-ok" role="status">
    {t('datasource.testOk', { ms: probe.latencyMs })}{probe.server ? ` · ${probe.server}` : ''}
  </p>
  if (probe || error) return <p className="probe-fail" role="alert">{error || probe?.error || t('datasource.testFailed')}</p>
  return null
}
