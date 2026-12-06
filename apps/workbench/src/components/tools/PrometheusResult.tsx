import { lazy, Suspense } from 'react'
import { Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import type { PrometheusResult } from '@console/types'
import { list, object, text } from './shared'

const PrometheusChart = lazy(() => import('../../chart-spec/render/PrometheusChart'))

// These records come from the conversation log and can predate the UI reading them.
export function isPrometheusResult(value: Record<string, unknown>): value is Record<string, unknown> & PrometheusResult {
  return ['matrix', 'vector', 'scalar', 'string'].includes(String(value.type)) && Array.isArray(value.series)
}

export function PrometheusResultView({ result, name }: { result: PrometheusResult; name?: string }) {
  return <Suspense fallback={<Spinner />}><PrometheusChart result={result} name={name} /></Suspense>
}

export function PrometheusDiscoveryView({ name, result }: { name: 'prometheus_list' | 'prometheus_metrics'; result: Record<string, unknown> }) {
  const { t } = useI18n()
  const names = name === 'prometheus_list' ? list(result.connections).map((entry) => text(object(entry).name)) :
    list(result.names).map(text)
  const visible = names.filter((entry): entry is string => Boolean(entry))
  if (visible.length === 0) return <p className="prometheus-result-notice">
    {t(name === 'prometheus_list' ? 'prometheus.noConnections' : 'prometheus.noMetricMatches')}
  </p>
  return <div className="tool-doclist">
    {visible.map((entry, index) => <div className="tool-doclist-row" key={index}>
      <span className="tool-doclist-title" title={entry}>{entry}</span>
    </div>)}
    {result.truncated ? <p className="prometheus-result-notice">{t('prometheus.narrowMetricSearch')}</p> : null}
  </div>
}
