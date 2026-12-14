import { useEffect, useId, useRef, useState, type CSSProperties } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { ApiError, workbenchApi as api } from '@console/lib/api'
import { utf8Length } from '@console/lib/validation'
import { Button, Field, IconButton, InfoTip, Input, Modal, Select, Spinner, Tabs } from '@console/components/ui'
import { CodeField } from '@console/components/editor/CodeField'
import { LocalizedTextField, trimLocalizedValue } from '@console/components/LocalizedContent'
import { ChevronDownIcon, ChevronLeftIcon, ChevronRightIcon, CloseIcon, PlayIcon, PlusIcon, SearchIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import type { Dashboard, DashboardPanel, DashboardPrometheusQuery, DashboardPrometheusSource, DashboardViz } from '@console/types'
import { PrometheusMetricPager, usePrometheusMetricPages } from '../../../components/PrometheusMetricPages'
import { dashboardDrafts } from '../../../state/dashboardDraft'
import { useDashboardDraft, type EmbeddedPanelSource } from '../model/useDashboardDraft'
import { useSpace } from '../../../state/space'
import { workspaceRouteID } from '../../../routing/workspaceUrl'
import { PageHead, PanelResize, PanelSearch, useContainerWidth, usePanelResize, useUnsavedNavigation } from '../../shell/Pane'
import { ChartTypes } from './ChartTypes'
import { Group, StyleSection } from './PanelSettings'
import { displayFor, parseDashboard, parseDashboardBody, panelPosition, type PanelDisplay } from '../model/dashboard'
import { MAX_PROMETHEUS_QUERIES, prometheusQueries, PrometheusPanelResults, runPrometheusPanel } from '../board/PrometheusPanel'
import '../board/dashboard-content.css'

const ranges = [
  { seconds: 300, key: 'prometheus.last5m' },
  { seconds: 900, key: 'prometheus.last15m' },
  { seconds: 3600, key: 'prometheus.last1h' },
  { seconds: 21600, key: 'prometheus.last6h' },
  { seconds: 86400, key: 'prometheus.last24h' },
  { seconds: 604800, key: 'prometheus.last7d' },
] as const
const units = [
  { value: 'none', label: 'dashboards.formatPlain' },
  { value: 'short', label: 'dashboards.formatShort' },
  { value: 'percent', label: 'dashboards.formatPercent' },
  { value: 'bytes', label: 'dashboards.formatBytes' },
  { value: 'duration', label: 'dashboards.formatDuration' },
  { value: 'scientific', label: 'dashboards.formatScientific' },
] as const

const metricExpression = (name: string) => /^[a-zA-Z_:][a-zA-Z0-9_:]*$/.test(name) ? name : '{__name__=' + JSON.stringify(name) + '}'

function nextQueryId(queries: DashboardPrometheusQuery[]) {
  return 'ABCDEFGHIJKLMNOPQRSTUVWXYZ'.split('').find((id) => !queries.some((query) => query.id === id))!
}

export function PrometheusExplorePage({ source }: { source?: EmbeddedPanelSource } = {}) {
  const { t, errorText } = useI18n()
  const { homeKey, href } = useSpace()
  const navigate = useNavigate()
  const route = useParams()
  const id = workspaceRouteID(source?.id ?? route.id ?? '')
  const panelId = source ? source.panelId : route.panelId
  const [params] = useSearchParams()
  const boardParams = new URLSearchParams(params)
  boardParams.delete('section')
  const target = source?.returnTo ?? href(`/dashboard/${id}${boardParams.size ? `?${boardParams}` : ''}`)
  const dashboardQuery = useQuery({
    queryKey: ['dashboard', homeKey, id],
    queryFn: async () => {
      const response = await api.dashboard(id)
      if ((response.dashboard.groupId ?? '') !== homeKey) throw new Error(t('dashboards.notFound'))
      return { dashboard: parseDashboard(response.dashboard) }
    },
  })
  const dashboard = dashboardQuery.data?.dashboard
  const sharedQuery = useDashboardDraft(id, dashboard?.canEdit === true)
  const local = dashboard ? dashboardDrafts.get(homeKey, id) : null
  const shared = dashboard?.canEdit ? sharedQuery.data?.draft : undefined
  const body = local?.body ?? shared?.body ?? dashboard?.body
  const editing = body?.panels.find((panel) => panel.id === panelId)
  if (!dashboard || dashboard.canEdit === false || dashboard.canEdit === true && !sharedQuery.isSuccess ||
    panelId && !editing?.prometheus) return <main className="wb-main">
    <PageHead toggle={<IconButton label={t('dashboards.returnToBoard')} onClick={() => navigate(target)}><ChevronLeftIcon size={17} /></IconButton>}>
      <h1 className="wb-page-title">{t('prometheus.editPanel')}</h1>
    </PageHead>
    <div className="content">{dashboardQuery.isPending || dashboard?.canEdit && sharedQuery.isPending ? <Spinner /> : <p role="alert" className="field-error">
      {dashboardQuery.isError || sharedQuery.isError ? errorText(dashboardQuery.error ?? sharedQuery.error) : t('dashboards.notFound')}</p>}</div>
  </main>
  return <PrometheusExploreEditor key={`${homeKey}:${id}:${panelId ?? 'new'}`}
    dashboard={{ ...dashboard, ...(shared ? { name: shared.name, description: shared.description, body: shared.body, version: shared.baseVersion } : {}) }}
    draftVersion={local ? local.draftVersion ?? 0 : shared?.version ?? 0} editing={editing} target={target} />
}

function PrometheusExploreEditor({ dashboard, draftVersion, editing, target }: {
  dashboard: Dashboard; draftVersion: number; editing?: DashboardPanel; target: string
}) {
  const { t, errorText } = useI18n()
  const { homeKey } = useSpace()
  const navigate = useNavigate()
  const previous = editing?.prometheus
  const [opened] = useState(() => ({ dashboard, draftVersion, editing }))
  const [connection, setConnection] = useState(previous?.connectionId ?? '')
  const [queries, setQueries] = useState<DashboardPrometheusQuery[]>(previous ? prometheusQueries(previous) : [{ id: 'A', expression: '' }])
  const [range, setRange] = useState(previous?.rangeSeconds ?? 900)
  const [step, setStep] = useState(previous?.stepSeconds ?? 0)
  const [mode, setMode] = useState(previous?.mode ?? 'range')
  const [title, setTitle] = useState(editing?.title ?? '')
  const [viz, setViz] = useState<DashboardViz>(editing?.viz ?? { kind: 'line', x: 'time', y: 'value' })
  const [format, setFormat] = useState<DashboardPanel['format']>(editing?.format)
  const [active, setActive] = useState(queries[0].id)
  const [search, setSearch] = useState('')
  const [term, setTerm] = useState('')
  const metricList = useRef<HTMLDivElement>(null)
  const [settingsTab, setSettingsTab] = useState<'chart' | 'style'>('chart')
  const [compactTab, setCompactTab] = useState<'metrics' | 'preview' | 'settings'>('preview')
  const compactTabsId = useId()
  const settingsTabsId = useId()
  const [problem, setProblem] = useState('')
  const { ref, width } = useContainerWidth<HTMLElement>()
  const compact = width < 900
  const left = usePanelResize({ storageKey: 'wb.pane.width:explore.fields', initialWidth: 220, minWidth: 190,
    maxWidth: 440, availableWidth: width - 280, contentMinWidth: 400 })
  const right = usePanelResize({ storageKey: 'wb.pane.width:explore.config', initialWidth: 280, minWidth: 240,
    maxWidth: 400, availableWidth: width - left.width, contentMinWidth: 400, side: 'right' })
  const [baseline] = useState(() => JSON.stringify({ connection, queries, range, step, mode, title, viz, format }))
  const dirty = baseline !== JSON.stringify({ connection, queries, range, step, mode, title, viz, format })
  const navigation = useUnsavedNavigation(dirty)

  const connections = useQuery({
    queryKey: ['dashboard-prometheus-connections', homeKey],
    queryFn: () => api.prometheus.connections(homeKey), retry: false,
  })
  const sources = connections.data?.items ?? []
  const connectionId = connection || sources[0]?.id || ''
  const hasSource = sources.some((source) => source.id === connectionId)
  useEffect(() => {
    const timer = window.setTimeout(() => setTerm(search.trim()), 220)
    return () => window.clearTimeout(timer)
  }, [search])
  const searching = term !== search.trim()
  const metrics = usePrometheusMetricPages({
    connection: connectionId, group: homeKey, search: term, enabled: hasSource && !searching,
  })
  useEffect(() => { if (metricList.current) metricList.current.scrollTop = 0 }, [connectionId, term, metrics.page])
  const preview = useMutation({ mutationFn: (source: DashboardPrometheusSource) => runPrometheusPanel(source, homeKey) })
  const source: DashboardPrometheusSource = {
    connectionId, queries: queries.map((query) => ({ id: query.id, expression: query.expression.trim(),
      ...(query.legend?.trim() ? { legend: query.legend.trim() } : {}) })),
    rangeSeconds: range, ...(step ? { stepSeconds: step } : {}), mode,
  }
  const requestKey = (item: DashboardPrometheusSource | undefined) => JSON.stringify(item && {
    ...item, queries: prometheusQueries(item).map(({ id, expression }) => ({ id, expression })),
  })
  const matching = requestKey(preview.variables) === requestKey(source)
  const outcomes = matching && preview.data?.map((outcome) => ({
    ...outcome, query: source.queries!.find((query) => query.id === outcome.query.id)!,
  }))
  const valid = hasSource && source.queries!.every((query) => query.expression &&
    utf8Length(query.expression) <= 16384 && utf8Length(query.legend ?? '') <= 256)
  const ready = valid && !preview.isPending
  const run = () => preview.mutate(source)
  const addQuery = (expression = '') => {
    const blank = expression ? queries.find((query) => !query.expression.trim()) : undefined
    if (blank) {
      setQueries((items) => items.map((query) => query.id === blank.id ? { ...query, expression } : query))
      setActive(blank.id)
    } else if (queries.length < MAX_PROMETHEUS_QUERIES) {
      const query = { id: nextQueryId(queries), expression }
      setQueries((items) => [...items, query])
      setActive(query.id)
    }
    if (compact && compactTab === 'metrics') {
      document.getElementById(`${compactTabsId}-tab-preview`)?.focus({ preventScroll: true })
      setCompactTab('preview')
    }
  }
  const updateQuery = (id: string, patch: Partial<DashboardPrometheusQuery>) => {
    setQueries((items) => items.map((query) => query.id === id ? { ...query, ...patch } : query))
  }
  const setKind = (kind: DashboardViz['kind']) => {
    setViz({ ...displayFor(kind, viz), kind, ...(kind === 'table' ? {} : { x: 'time', y: 'value' }) })
    if (kind !== 'table') setMode('range')
  }
  const apply = () => {
    if (!ready) return
    try {
      const draft = dashboardDrafts.get(homeKey, opened.dashboard.id)
      const body = draft?.body ?? opened.dashboard.body
      const previousPanel = opened.editing
      const position = previousPanel ?? panelPosition(body.panels.filter((panel) => !panel.section), 8, 8, body.grid.columns)
      const fallback = source.queries!.length === 1 ? source.queries![0].legend || source.queries![0].expression.slice(0, 120) : 'Prometheus'
      const built: DashboardPanel = {
        id: previousPanel?.id ?? Math.random().toString(36).slice(2, 10),
        x: position.x, y: position.y, w: position.w, h: position.h,
        prometheus: source, viz, title: trimLocalizedValue(title) ?? fallback, ...(format ? { format } : {}),
      }
      const panels = previousPanel ? body.panels.map((panel) => panel.id === previousPanel.id ? built : panel) : [...body.panels, built]
      dashboardDrafts.set(homeKey, opened.dashboard.id, {
        name: draft?.name ?? opened.dashboard.name, description: draft?.description ?? opened.dashboard.description,
        baseVersion: draft?.baseVersion ?? opened.dashboard.version, draftVersion: opened.draftVersion,
        body: parseDashboardBody({ ...body, panels }),
      })
      navigation.afterSave(target)
    } catch (error) {
      setProblem(errorText(error))
    }
  }

  const selectConnection = (value: string) => {
    setConnection(value)
    setSearch('')
    setTerm('')
  }
  const sourceSelect = <Select aria-label={t('prometheus.connection')} value={connectionId}
    disabled={connections.isPending || !sources.length} onChange={(event) => selectConnection(event.target.value)}>
    {!hasSource ? <option value={connectionId}>{t(connectionId ? 'prometheus.panelUnavailable' : 'prometheus.chooseConnection')}</option> : null}
    {sources.map((entry) => <option value={entry.id} key={entry.id}>{entry.name}</option>)}
  </Select>
  const display = displayFor(viz.kind, viz)
  const patchDisplay = (next: PanelDisplay) => setViz({ ...viz, ...next })
  const metricsVisible = !compact || compactTab === 'metrics'
  const settingsVisible = !compact || compactTab === 'settings'
  const previewVisible = !compact || compactTab === 'preview'
  const compactPanel = (value: typeof compactTab) => compact ? ({
    role: 'tabpanel',
    id: `${compactTabsId}-panel-${value}`,
    'aria-labelledby': `${compactTabsId}-tab-${value}`,
  }) : undefined
  const inactiveSettingsTab = settingsTab === 'chart' ? 'style' : 'chart'

  return <main ref={ref} className="wb-main wb-explore wb-explore-content wb-prometheus-explore"
    data-resizing={left.resizing || right.resizing || undefined}
    style={{ '--explore-fields-width': `${left.width}px`, '--explore-config-width': `${right.width}px` } as CSSProperties}>
    <PageHead toggle={<Button size="sm" variant="ghost" icon={<ChevronLeftIcon size={16} />} className="wb-panel-back"
      aria-label={t('dashboards.returnToBoard')} title={t('dashboards.returnToBoard')}
      onClick={() => navigate(target)}><span>{t('dashboards.returnToBoard')}</span></Button>}
      action={<div className="wb-dashboard-actions wb-explore-actions">
        <Button size="sm" variant="primary" disabled={!ready} onClick={apply}>{t('dashboards.savePanel')}</Button>
      </div>}>
      <div className="wb-dashboard-heading"><h1 className="wb-explore-title">{t(editing ? 'prometheus.editPanel' : 'prometheus.addPanel')}</h1>
        <div className="wb-prometheus-source-select">{sourceSelect}</div>
      </div>
    </PageHead>
    {problem ? <p className="field-error" role="alert">{problem}</p> : null}
    {connections.isError ? <div className="wb-dashboard-inline-status" role="alert">
      <span>{errorText(connections.error)}</span>
      <Button size="sm" loading={connections.isFetching} onClick={() => void connections.refetch()}>{t('common.retry')}</Button>
    </div> : connections.isSuccess && !sources.length
      ? <p className="wb-dashboard-inline-status" role="status">{t('prometheus.noConnections')}</p> : null}
    <Modal open={navigation.blocker.state === 'blocked'} onClose={navigation.cancel}
      title={t('dashboards.unsavedTitle')} description={t('dashboards.unsavedHint')}
      footer={<><Button onClick={navigation.cancel}>{t('dashboards.keepEditing')}</Button>
        <Button variant="primary" onClick={navigation.discard}>{t('dashboards.leaveDraft')}</Button></>}><span /></Modal>
    {compact ? <div className="wb-prometheus-compact-tabs"><Tabs id={compactTabsId} value={compactTab} onChange={setCompactTab}
      label={t('prometheus.editPanel')} items={[
        { value: 'metrics', label: t('prometheus.metrics') }, { value: 'preview', label: t('prometheus.preview') },
        { value: 'settings', label: t('nav.settings') },
      ]} /></div> : null}
    <div className="wb-explore-body" data-mobile-tab={compact ? compactTab : undefined}>
      <aside className="wb-explore-fields" {...compactPanel('metrics')} aria-label={compact ? undefined : t('prometheus.metrics')} hidden={!metricsVisible}>
        <div className="wb-explore-search">
          <PanelSearch placeholder={t('prometheus.searchMetric')} value={search} onChange={setSearch} icon={<SearchIcon size={14} />} />
        </div>
        <div className="wb-prometheus-metric-heading">
          <strong>{t('prometheus.metrics')}</strong><InfoTip label={t('prometheus.metrics')}>{t('prometheus.metricAddHelp')}</InfoTip>
        </div>
        {metrics.isLoading ? <Spinner /> : null}
        {!searching && metrics.isError ? <div>
          <p role="alert" className="field-error">{errorText(metrics.error)}</p>
          {!metrics.names ? <Button size="sm" onClick={metrics.restart}>{t('common.retry')}</Button> : null}
        </div> : null}
        <div className="wb-prometheus-metric-list" ref={metricList}>
          {!searching && metrics.names?.map((metric) => <button type="button" key={metric}
            className="wb-prometheus-metric" title={metric}
            disabled={queries.length >= MAX_PROMETHEUS_QUERIES && queries.every((query) => query.expression.trim())}
            onClick={() => addQuery(metricExpression(metric))}>
            <span>{metric}</span><PlusIcon size={13} />
          </button>)}
          {!searching && metrics.names?.length === 0 ? <p className="wb-explore-empty">{t('prometheus.noMetricMatches')}</p> : null}
        </div>
        {!searching ? <PrometheusMetricPager metrics={metrics} /> : null}
      </aside>
      {!compact ? <PanelResize resize={left} label={t('prometheus.metrics')} /> : null}
      <section className="wb-explore-canvas wb-content-frame wb-prometheus-canvas" {...compactPanel('preview')} hidden={!previewVisible}>
        <div className="wb-prometheus-toolbar">
          <Select aria-label={t('prometheus.panelRange')} value={range} disabled={mode === 'instant'}
            onChange={(event) => setRange(Number(event.target.value))}>
            {ranges.every((option) => option.seconds !== range) ? <option value={range}>{t('prometheus.customRange', { seconds: range })}</option> : null}
            {ranges.map((option) => <option value={option.seconds} key={option.seconds}>{t(option.key)}</option>)}
          </Select>
          <Select aria-label={t('prometheus.evaluation')} value={mode} onChange={(event) => {
            const next = event.target.value as 'range' | 'instant'
            setMode(next)
            if (next === 'instant') setViz({ ...displayFor('table', viz), kind: 'table' })
          }}>
            <option value="range">{t('prometheus.range')}</option>
            <option value="instant">{t('prometheus.instant')}</option>
          </Select>
          <div className="wb-prometheus-step">
            <Input aria-label={t('prometheus.step')} title={t('prometheus.step')} type="number" min={1} max={2678400}
              value={step || ''} placeholder={t('prometheus.autoStep')} disabled={mode === 'instant'}
              onChange={(event) => setStep(Math.min(2678400, Math.max(0, Math.round(Number(event.target.value) || 0))))} />
          </div>
          <Button size="sm" icon={<PlayIcon size={14} />} variant="primary" disabled={!valid} loading={preview.isPending}
            onClick={run}>{t('prometheus.run')}</Button>
        </div>
        <div className="wb-prometheus-preview">
          {preview.isPending ? <p className="wb-explore-placeholder" role="status">{t('prometheus.running')}</p> :
            outcomes ? <PrometheusPanelResults outcomes={outcomes} panel={{ viz, format }} showErrors={false} /> :
              <p className="wb-explore-placeholder">{t(preview.data ? 'prometheus.previewChanged' : 'prometheus.panelPreviewHint')}</p>}
          {preview.error ? <p className="field-error" role="alert">{errorText(preview.error)}</p> : null}
        </div>
        <div className="wb-prometheus-query-bank">
          <div className="wb-prometheus-query-bank-head">
            <h2>{t('prometheus.queries')}</h2>
            <Button size="sm" variant="ghost" icon={<PlusIcon size={15} />}
              disabled={queries.length >= MAX_PROMETHEUS_QUERIES} onClick={() => addQuery()}>{t('prometheus.addQuery')}</Button>
          </div>
          {queries.map((query) => {
            const expanded = query.id === active
            const failure = matching ? preview.data?.find((outcome) => outcome.query.id === query.id)?.error : undefined
            return <section className="wb-prometheus-query" key={query.id}>
              <div className="wb-prometheus-query-head">
                <button type="button" aria-expanded={expanded} className="wb-prometheus-query-toggle"
                  onClick={() => setActive((id) => id === query.id ? '' : query.id)}>
                  {expanded ? <ChevronDownIcon size={14} /> : <ChevronRightIcon size={14} />}
                  <strong>{query.id}</strong><span title={query.expression}>{query.legend || query.expression || 'PromQL'}</span>
                </button>
                <IconButton label={t('prometheus.removeQuery', { id: query.id })} disabled={queries.length <= 1} onClick={() => {
                  const next = queries.filter((item) => item.id !== query.id)
                  setQueries(next)
                  if (active === query.id) setActive(next[0].id)
                }}><CloseIcon size={14} /></IconButton>
              </div>
              {expanded ? <div className="wb-prometheus-query-body">
                <Field label={`PromQL ${query.id}`} hideLabel required validation={!query.expression.trim() ? t('validation.required')
                  : utf8Length(query.expression.trim()) > 16384 ? t('validation.maxBytes', { count: 16384 }) : undefined}>
                  <CodeField label={`PromQL ${query.id}`} value={query.expression} language="promql" height="6rem"
                    onChange={(expression) => updateQuery(query.id, { expression })} />
                </Field>
                <Field label={t('prometheus.legend')} help={t('prometheus.legendHelp')}
                  validation={utf8Length(query.legend?.trim() ?? '') > 256 ? t('validation.maxBytes', { count: 256 }) : undefined}>
                  <Input value={query.legend ?? ''} placeholder={t('prometheus.autoLegend')}
                    onChange={(event) => updateQuery(query.id, { legend: event.target.value })} />
                </Field>
              </div> : null}
              {failure ? <p className="wb-prometheus-query-error field-error" role="alert">
                {failure instanceof ApiError && [403, 404].includes(failure.status) ? t('prometheus.panelUnavailable') : errorText(failure)}
              </p> : null}
            </section>
          })}
        </div>
      </section>
      {!compact ? <PanelResize resize={right} label={t('dashboards.mobileConfig')} /> : null}
      <aside className="wb-explore-config" {...compactPanel('settings')} aria-label={compact ? undefined : t('dashboards.mobileConfig')} hidden={!settingsVisible}>
        <Tabs id={settingsTabsId} className="wb-explore-tabs" value={settingsTab} onChange={setSettingsTab} label={t('dashboards.mobileConfig')} items={[
          { value: 'chart', label: t('dashboards.tabChart') }, { value: 'style', label: t('dashboards.tabStyle') },
        ]} />
        <div id={`${settingsTabsId}-panel-${inactiveSettingsTab}`} aria-labelledby={`${settingsTabsId}-tab-${inactiveSettingsTab}`} role="tabpanel" hidden />
        <div className="wb-prometheus-settings-panel" id={`${settingsTabsId}-panel-${settingsTab}`}
          aria-labelledby={`${settingsTabsId}-tab-${settingsTab}`} role="tabpanel">
          {settingsTab === 'chart' ? <>
            <LocalizedTextField label={t('dashboards.panelTitle')} value={title} onChange={setTitle} tabs maxLength={120} />
            <ChartTypes selected={viz.kind} kinds={['line', 'bar', 'area', 'table']} fits={() => true} onSelect={setKind} />
            <Group title={t('dashboards.numberFormatting')}>
              <Field label={t('dashboards.formatUnit')}><Select value={format?.unit ?? 'none'} onChange={(event) =>
                setFormat({ ...format, unit: event.target.value as NonNullable<DashboardPanel['format']>['unit'] })}>
                {units.map((unit) => <option value={unit.value} key={unit.value}>{t(unit.label)}</option>)}
              </Select></Field>
              <Field label={t('dashboards.formatDecimals')}><Input type="number" min={0} max={6}
                value={String(format?.decimals ?? 2)} onChange={(event) => setFormat({
                  ...format, decimals: Math.min(6, Math.max(0, Math.round(Number(event.target.value) || 0))),
                })} /></Field>
            </Group>
          </> : <StyleSection kind={viz.kind} display={display} keys={[]} numericKeys={[]} shown={(key) => key}
            twoAxes={false} percentStack={false} onChange={patchDisplay} t={t} />}
        </div>
      </aside>
    </div>
  </main>
}
