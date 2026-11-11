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
  if (literal) return <span className={raw === null || raw === undefined || raw === '' ? 'fl' : undefined}>{raw === null || raw === undefined || raw === '' ? '-' : String(raw)}</span>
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
