import {
  reportFigure, reportStatus, reportTone,
  type ReportMetric, type ReportValue,
} from '@console/lib/report'

export function ReportCell({ value, metric, raw, locale, literal = false }: {
  value?: ReportValue
  metric?: ReportMetric
  raw?: unknown
  locale: string
  literal?: boolean
}) {
  if (literal) {
    const missing = raw === null || raw === undefined || raw === '' ||
      typeof raw === 'number' && !Number.isFinite(raw) ||
      typeof raw === 'string' && /^(NaN|undefined|null|[+-]?Infinity)$/i.test(raw.trim())
    return <span className={missing ? 'fl' : undefined}>{missing ? '-' : String(raw)}</span>
  }
  const number = value ? value.value : raw
  const badge = value ? reportStatus(value, locale, metric?.maturity?.days ?? 7) : undefined
  const tone = value && metric ? reportTone(value, metric) : undefined
  const text = reportFigure(number, metric)
  return (
    <span className={tone ? `wb-report-${tone}` : text === '-' ? 'fl' : undefined}>
      {badge && value?.value === null ? null : text}
      {badge ? <span className="wb-report-badge">{badge}</span> : null}
    </span>
  )
}
