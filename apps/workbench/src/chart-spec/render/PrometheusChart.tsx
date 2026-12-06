import { PrometheusSampleNotices, PrometheusSamples, prometheusLabel } from '@console/components/PrometheusSamples'
import { useI18n } from '@console/i18n'
import type { PrometheusResult } from '@console/types'
import type { ChartPanel, ChartViz } from '../model/spec'
import ChartCard from './ChartCard'

interface NamedResult {
  id: string
  legend?: string
  result: PrometheusResult
}

interface Options {
  name?: string
  bare?: boolean
  viz?: ChartViz
  format?: ChartPanel['format']
  multiple?: boolean
}

type Props = Options & ({ result: PrometheusResult; results?: never } | { result?: never; results: NamedResult[] })

export default function PrometheusChart({ result, results, name, bare = false, viz, format, multiple }: Props) {
  const { t, locale } = useI18n()
  if (result && (result.type !== 'matrix' || !result.series.some((item) => item.samples.length > 1))) {
    return <PrometheusSamples result={result} name={name} />
  }
  const batches = results ?? [{ id: 'A', result: result! }]
  const seriesFields: { key: string; label: string; samples: PrometheusResult['series'][number]['samples'] }[] = []
  const used = new Set<string>()
  for (const batch of batches) {
    const source = batch.result.series
    const first = source[0]?.labels ?? {}
    const varying = new Set(source.flatMap((item) => Object.keys(item.labels))
      .filter((key) => source.some((item) => item.labels[key] !== first[key])))
    source.forEach((item, index) => {
      const distinct = Object.fromEntries(Object.entries(item.labels).filter(([key]) => varying.has(key)))
      const labels = prometheusLabel(distinct)
      const alias = batch.legend?.trim()
      const expanded = alias?.replace(/\{\{\s*([^{}]+?)\s*\}\}/g, (_match, key: string) => item.labels[key] ?? '')
      const fallback = source.length === 1 ? t('prometheus.value') : t('prometheus.seriesAt', { index: index + 1 })
      const description = expanded || labels || item.labels.__name__ || fallback
      const proposed = multiple ? (expanded ? description : `${batch.id} · ${description}`) : description
      // A legend can intentionally be the same for two queries, but a data column cannot.
      let label = proposed
      if (used.has(label)) label = `${proposed} (${batch.id}-${index + 1})`
      used.add(label)
      seriesFields.push({ key: `${batch.id}_${index}`, label, samples: item.samples })
    })
  }

  const rows = new Map<number, Array<number | string | null>>()
  seriesFields.forEach((field, index) => {
    for (const point of field.samples) {
      let row = rows.get(point.time)
      if (!row) rows.set(point.time, row = Array<number | string | null>(seriesFields.length).fill(null))
      const value = Number(point.value)
      row[index] = Number.isFinite(value) ? value : viz?.kind === 'table' ? point.value : null
    }
  })
  const ordered = [...rows].sort(([a], [b]) => a - b)
  const notice = batches.map((batch) => <PrometheusSampleNotices key={batch.id} result={batch.result} />)
  if (!ordered.length) return <>{notice}<p className="prometheus-result-notice">{t('prometheus.noSamples')}</p></>

  const firstTime = new Date(ordered[0][0] * 1000)
  const lastTime = new Date(ordered.at(-1)![0] * 1000)
  const subMinute = ordered.some(([time], index) => index > 0 && time - ordered[index - 1][0] < 60)
  const timeLabel = new Intl.DateTimeFormat(locale, {
    ...(firstTime.toDateString() !== lastTime.toDateString() ? { month: 'short', day: 'numeric' } : {}),
    ...(firstTime.getTimezoneOffset() !== lastTime.getTimezoneOffset() ? { timeZoneName: 'shortOffset' } : {}),
    hour: '2-digit', minute: '2-digit', second: subMinute || ordered.length === 1 ? '2-digit' : undefined,
  })
  const labels = Object.fromEntries([['time', t('prometheus.time')], ...seriesFields.map(({ key, label }) => [key, label])])
  const kind = viz?.kind ?? 'line'
  const panel: ChartPanel = {
    data: {
      columns: ['time', ...seriesFields.map(({ key }) => key)],
      rows: ordered.map(([time, values]) => [timeLabel.format(time * 1000), ...values]),
    },
    viz: { ...viz, kind, x: 'time', series: seriesFields.map(({ key }) => ({ key, type: kind === 'bar' ? 'bar' : 'line' })) },
    labels,
    format,
  }
  return <>{notice}<ChartCard panel={panel} bare={bare} captionless /></>
}
