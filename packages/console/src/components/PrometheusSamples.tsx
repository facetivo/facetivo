import { useI18n } from '../i18n'
import type { PrometheusResult } from '../types'
import './prometheus-samples.css'

export function prometheusLabel(labels: Record<string, string>) {
  return Object.entries(labels).sort(([a], [b]) => a.localeCompare(b)).map(([key, value]) => `${key}=${value}`).join(', ')
}

export function PrometheusSampleNotices({ result }: { result: PrometheusResult }) {
  const { t } = useI18n()
  return <>
    {result.truncated ? <p className="prometheus-result-notice">{t('prometheus.truncated')}</p> : null}
    {result.warnings?.map((warning, index) => <p className="prometheus-result-notice" key={index}>{warning}</p>)}
  </>
}

export function PrometheusSamples({ result, limit, offset = 0, name }: {
  result: PrometheusResult; limit?: number; offset?: number; name?: string
}) {
  const { t, locale } = useI18n()
  const date = new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'medium' })
  const rows = result.series.flatMap((series, index) => {
    const label = prometheusLabel(series.labels) || (result.series.length > 1 ? t('prometheus.seriesAt', { index: index + 1 }) : '—')
    return series.samples.map((point) => ({ label, point }))
  })
  const visible = rows.slice(offset, limit === undefined ? undefined : offset + limit)
  return <div className="prometheus-samples">
    <PrometheusSampleNotices result={result} />
    {rows.length === 0 ? <p className="prometheus-result-notice">{t('prometheus.noSamples')}</p> :
      <div className="prometheus-samples-scroll">
        <table aria-label={name ?? t('prometheus.samples')}>
          <thead><tr><th>{t('prometheus.series')}</th><th>{t('prometheus.time')}</th><th>{t('prometheus.value')}</th></tr></thead>
          <tbody>{visible.map(({ label, point }, index) =>
            <tr key={offset + index}>
              <td><span title={label}>{label}</span></td>
              <td>{date.format(point.time * 1000)}</td>
              <td><span title={point.value}>{point.value}</span></td>
            </tr>)}</tbody>
        </table>
      </div>}
  </div>
}
