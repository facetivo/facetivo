import { useEffect, useRef } from 'react'
import { useQuery } from '@tanstack/react-query'
import { ApiError, workbenchApi as api } from '@console/lib/api'
import { Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import type { DashboardPanel, DashboardPrometheusQuery, DashboardPrometheusSource, PrometheusResult } from '@console/types'
import PrometheusChart from '../../../chart-spec/render/PrometheusChart'
import type { ChartChrome } from '../../../chart-spec/render/ChartCard'

export const MAX_PROMETHEUS_QUERIES = 16

export function prometheusQueries(source: DashboardPrometheusSource): DashboardPrometheusQuery[] {
  return source.queries ?? [{ id: 'A', expression: source.expression ?? '' }]
}

export type PrometheusOutcome = { query: DashboardPrometheusQuery; result: PrometheusResult; error?: never } |
  { query: DashboardPrometheusQuery; result?: never; error: unknown }

// A panel's expressions are independent, with one evaluation window. One rejected expression
// leaves the other results available, and the renderer reports the error beside its query ID.
export async function runPrometheusPanel(source: DashboardPrometheusSource, group?: string): Promise<PrometheusOutcome[]> {
  const end = Date.now()
  const stepSeconds = Math.max(5, Math.ceil(source.rangeSeconds / 240), source.stepSeconds ?? 0)
  const window = source.mode === 'instant' ? { at: new Date(end).toISOString() } : {
    start: new Date(end - source.rangeSeconds * 1000).toISOString(),
    end: new Date(end).toISOString(), stepSeconds,
  }
  return Promise.all(prometheusQueries(source).map(async (query): Promise<PrometheusOutcome> => {
    try {
      const response = await api.prometheus.run(source.connectionId, { ...window, expression: query.expression }, group)
      return { query, result: response.result }
    } catch (error) {
      return { query, error }
    }
  }))
}

export function PrometheusPanelResults({ outcomes, panel, bare = false, showErrors = true }: {
  outcomes: PrometheusOutcome[]; panel: Pick<DashboardPanel, 'viz' | 'format'>; bare?: boolean; showErrors?: boolean
}) {
  const { t, errorText } = useI18n()
  const results = outcomes.flatMap(({ query, result }) => result ? [{ id: query.id, legend: query.legend, result }] : [])
  const failed = outcomes.filter((outcome) => !outcome.result)
  return <>
    {showErrors && failed.map(({ query, error }) => {
      const unavailable = error instanceof ApiError && [403, 404].includes(error.status)
      return <p key={query.id} className="field-error wb-prometheus-panel-error" role="alert">
        <strong>{query.id}</strong> {unavailable ? t('prometheus.panelUnavailable') : errorText(error)}
      </p>
    })}
    {results.length ? <PrometheusChart results={results} multiple={outcomes.length > 1} viz={panel.viz} format={panel.format} bare={bare} /> : null}
  </>
}

export function PrometheusPanel({ panel, group, report }: {
  panel: DashboardPanel & { prometheus: DashboardPrometheusSource }; group: string; report: (chrome: ChartChrome | null) => void
}) {
  const source = panel.prometheus
  const { errorText } = useI18n()
  const query = useQuery({
    queryKey: ['dashboard-prometheus', group, source],
    queryFn: () => runPrometheusPanel(source, group),
    retry: false,
    staleTime: 0,
    refetchOnMount: 'always',
  })
  const { data, refetch, isFetching } = query
  const chrome = useRef(report)
  chrome.current = report
  useEffect(() => {
    chrome.current({
      rowCount: data?.reduce((sum, row) => sum + (row.result?.series.reduce((total, series) => total + series.samples.length, 0) ?? 0), 0) ?? 0,
      canRefresh: true, refreshing: isFetching, refresh: () => void refetch(),
      hasSql: false, sqlOpen: false, toggleSql: () => undefined,
    })
  }, [data, isFetching, refetch])
  if (query.isPending) return <div className="panel-loading" data-reading><Spinner /></div>
  if (query.isError) return <p className="field-error wb-prometheus-panel-error" role="alert">{errorText(query.error)}</p>
  return <PrometheusPanelResults outcomes={query.data} panel={panel} bare />
}
