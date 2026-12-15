import { useState } from 'react'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'
import { ApiError } from '@console/lib/api'
import type { PanelFilter, QueryFilter } from '@console/types'
import ChartCard, { validateAnswer, type ChartChrome } from './ChartCard'
import { parseChartSpec, type ChartPanel } from '../model/spec'
import { ConversationChartScope } from './ConversationChartScope'

const mocks = vi.hoisted(() => ({
  home: null as null | { homeKey: string }, ask: vi.fn(), compare: vi.fn(), csv: vi.fn(), shape: vi.fn(), object: vi.fn(),
}))
vi.mock('../../state/space', () => ({ useSpaceOrNull: () => mocks.home }))
vi.mock('@console/i18n', async (original) => ({ ...(await original<typeof import('@console/i18n')>()),
  useI18n: () => ({ locale: 'en', t: (key: string) => key, fieldText: () => ({}) }),
}))
vi.mock('@console/lib/api', async (original) => ({ ...(await original<typeof import('@console/lib/api')>()),
  workbenchApi: { askPanel: mocks.ask, askStatement: mocks.ask, comparePanel: mocks.compare, datasetShape: mocks.shape, storedObjectBody: mocks.object },
}))
vi.mock('../../components/tools/csv', () => ({ downloadCsv: mocks.csv }))
vi.mock('./Chart', () => ({ default: ({ drawn }: { drawn: unknown }) => <pre data-testid="drawn">{JSON.stringify(drawn)}</pre> }))

const data = { columns: ['amount', 'cost'], rows: [[5, 3]], rowCount: 1, truncated: false, elapsedMs: 2 }
const inline: ChartPanel = { data, viz: { kind: 'table' } }
const query: ChartPanel = { dataset: 'orders', question: { select: [{ key: 'amount', expr: { kind: 'column', name: 'amount' } }] }, viz: { kind: 'table' } }
const client = () => new QueryClient({ defaultOptions: { queries: { retry: false } } })
const wrap = (node: React.ReactNode, cache = client()) => <QueryClientProvider client={cache}><I18nProvider>{node}</I18nProvider></QueryClientProvider>

beforeEach(() => {
  mocks.home = null
  mocks.ask.mockResolvedValue(data)
  mocks.shape.mockResolvedValue({ dataset: { slug: 'orders', name: 'Orders', defaultLocale: 'en', columns: [], measures: [] } })
  mocks.object.mockResolvedValue(data)
})

it('does not report chrome again after a parent update, preventing live wrapper loops', async () => {
  const reports = vi.fn()
  let renders = 0
  function Host() {
    const [chrome, setChrome] = useState<ChartChrome | null>(null)
    renders++
    if (renders > 12) throw new Error('chrome render loop')
    return <><span data-testid="count">{chrome?.rowCount}</span><ChartCard panel={inline} onChrome={(next) => { reports(next); setChrome(next) }} /></>
  }
  render(wrap(<Host />))
  await waitFor(() => expect(screen.getByTestId('count').textContent).toBe('1'))
  expect(reports).toHaveBeenCalledTimes(1)
  expect(renders).toBeLessThan(5)
  expect(reports.mock.calls[0][0].canRefresh).toBe(false)
})

it('inspects the same live answer without asking again or losing the combination chart', async () => {
  mocks.home = { homeKey: 'team' }
  mocks.ask.mockResolvedValue({ ...data, columns: ['region', 'channel', 'sales', 'sales_p95'],
    rows: [['East', 'Web', 130, 50], ['West', 'Web', 240, 60]], rowCount: 2 })
  const parsed = parseChartSpec(JSON.stringify({
    sql: 'SELECT region, channel, sales, sales_p95 FROM summary',
    viz: { type: 'line', x: 'region', split: 'channel', series: [
      { key: 'sales', type: 'bar', axis: 'left' }, { key: 'sales_p95', type: 'line', axis: 'right' },
    ] },
  }))
  if (!parsed.ok) throw new Error(parsed.problem)
  render(wrap(<ChartCard inspectable panel={parsed.spec.panels[0]} />))
  const drawn = JSON.parse((await screen.findByTestId('drawn')).textContent!)
  expect(drawn.series).toMatchObject([{ type: 'bar', axis: 'left', values: [130, 240] },
    { type: 'line', axis: 'right', values: [50, 60] }])
  fireEvent.click(screen.getByRole('button', { name: 'dashboards.resultRows' }))
  expect(screen.getByRole('table')).toHaveTextContent('East')
  expect(screen.getByRole('table')).toHaveTextContent('240')
  fireEvent.click(screen.getByRole('button', { name: 'dashboards.returnChart' }))
  expect(JSON.parse((await screen.findByTestId('drawn')).textContent!)).toEqual(drawn)
  expect(mocks.ask).toHaveBeenCalledTimes(1)
})

it('live query result wrapper updates do not cause repeated chrome reports', async () => {
  mocks.home = { homeKey: '' }
  let renders = 0
  const reports = vi.fn()
  function Host() {
    const [chrome, setChrome] = useState<ChartChrome | null>(null)
    if (++renders > 20) throw new Error('live chrome render loop')
    return <><span data-testid="live-count">{chrome?.rowCount}</span><ChartCard panel={query} onChrome={(next) => { reports(next); setChrome(next) }} /></>
  }
  render(wrap(<Host />))
  await waitFor(() => expect(screen.getByTestId('live-count').textContent).toBe('1'))
  expect(reports.mock.calls.length).toBeLessThan(5)
  expect(renders).toBeLessThan(12)
})

it('public shares without inline data show unavailable without live/shape/object requests or endless loading', () => {
  render(wrap(<ChartCard panel={{ dataset: 'orders', objectId: 'snapshot', viz: { kind: 'table' } }} />))
  expect(screen.queryByText('workbench.chartReading')).toBeNull()
  expect(screen.getByText('workbench.chartUnavailable')).toBeTruthy()
  expect(mocks.ask).not.toHaveBeenCalled()
  expect(mocks.shape).not.toHaveBeenCalled()
  expect(mocks.object).not.toHaveBeenCalled()
})

it('chart caches are isolated by space and execution and shape requests carry the same space', async () => {
  mocks.home = { homeKey: 'first' }
  const cache = client()
  const view = render(wrap(<ChartCard panel={query} />, cache))
  await waitFor(() => expect(mocks.ask).toHaveBeenCalledTimes(1))
  expect(mocks.ask.mock.calls[0][2]).toBe('first')
  expect(mocks.shape).toHaveBeenCalledWith('orders', { group: 'first' })
  mocks.home = { homeKey: 'second' }
  view.rerender(wrap(<ChartCard panel={query} />, cache))
  await waitFor(() => expect(mocks.ask).toHaveBeenCalledTimes(2))
  expect(mocks.ask.mock.calls[1][2]).toBe('second')
  expect(cache.getQueryCache().findAll({ queryKey: ['chart'] })).toHaveLength(2)
})

it('only manual refreshKey changes trigger requests, not parent updates', async () => {
  mocks.home = { homeKey: '' }
  const cache = client()
  const view = render(wrap(<ChartCard panel={query} refreshKey={0} />, cache))
  await waitFor(() => expect(mocks.ask).toHaveBeenCalledTimes(1))
  expect(screen.queryByRole('button', { name: 'workbench.chartRefresh' })).toBeNull()
  view.rerender(wrap(<ChartCard panel={{ ...query }} refreshKey={0} />, cache))
  expect(mocks.ask).toHaveBeenCalledTimes(1)
  view.rerender(wrap(<ChartCard panel={query} refreshKey={1} />, cache))
  await waitFor(() => expect(mocks.ask).toHaveBeenCalledTimes(2))
})

it('refreshes a definition-backed panel on reopen and resolves the latest name under its saved alias', async () => {
  mocks.home = { homeKey: 'team' }
  const alias = 'definition_net_revenue_v2'
  const panel: ChartPanel = { ...query, question: { select: [{ key: alias, expr: { kind: 'definition', name: 'net_revenue', version: 2 } }] } }
  const initialShape = { ...(await mocks.shape()).dataset, defaultLocale: 'zh', dataDefinitions: [
    { name: 'net_revenue', kind: 'metric', labels: { zh: '净收入' }, expression: 'SUM(amount)', description: '' },
  ] }
  mocks.ask.mockResolvedValue({ ...data, columns: [alias], rows: [[5]] })
  mocks.shape.mockResolvedValue({ dataset: initialShape })
  const cache = client()
  const first = render(wrap(<ChartCard panel={panel} />, cache))
  expect(await screen.findByRole('columnheader', { name: '净收入' })).toBeVisible()
  first.unmount()

  mocks.ask.mockResolvedValue({ ...data, columns: [alias], rows: [[12]] })
  mocks.shape.mockResolvedValue({ dataset: { ...initialShape, dataDefinitions: [
    { ...initialShape.dataDefinitions[0], labels: { zh: '净销售额' } },
  ] } })
  render(wrap(<ChartCard panel={panel} />, cache))
  expect(await screen.findByRole('columnheader', { name: '净销售额' })).toBeVisible()
  expect(await screen.findByRole('cell', { name: '12' })).toBeVisible()
  expect(mocks.ask).toHaveBeenCalledTimes(2)
})

it('uses group conditions and fixed query conditions together and exports all returned rows', async () => {
  mocks.home = { homeKey: 'team' }
  const rows = [['North', 210], ['South', 30]]
  const answer = { columns: ['region_alias', 'orders'], rows, rowCount: rows.length, truncated: false, elapsedMs: 2 }
  mocks.ask.mockResolvedValue(answer)
  const panel = { ...query, labels: { region_alias: { en: 'Region' } } }
  const conditions: QueryFilter[] = [{ field: 'time', op: 'gte', values: ['2026-01-01'] }]
  const fixed: PanelFilter[] = [{ field: 'status', op: 'eq', values: ['done'] }]
  render(wrap(<ChartCard panel={panel} filters={conditions} fixedFilters={fixed} />))
  expect(await screen.findByRole('columnheader', { name: 'Region' })).toBeVisible()
  expect(mocks.ask).toHaveBeenCalledWith(expect.objectContaining({ filters: fixed }), conditions, 'team')
  fireEvent.click(screen.getByRole('button', { name: 'workbench.chartCsvTitle' }))
  expect(mocks.csv).toHaveBeenCalledWith('orders', answer.columns, rows)
  expect(mocks.ask).toHaveBeenCalledTimes(1)
})

it('labels boolean dimensions on axes and in rows without translating text lookalikes or changing CSV data', async () => {
  mocks.home = { homeKey: 'team' }
  const rows = [[true, 'true', 10], [false, 'false', 5]]
  const columns = ['paid', 'tag', 'orders']
  mocks.ask.mockResolvedValue({ ...data, columns, rows, rowCount: 2 })
  render(wrap(<ChartCard inspectable panel={{ sql: 'SELECT paid, tag, orders FROM orders',
    viz: { kind: 'bar', x: 'paid', split: 'tag', y: 'orders' } }} />))
  const drawn = JSON.parse((await screen.findByTestId('drawn')).textContent!)
  expect(drawn.labels).toEqual(['dashboards.filterTrue', 'dashboards.filterFalse'])
  expect(drawn.series.map((item: { dimensionValue: string }) => item.dimensionValue)).toEqual(['true', 'false'])
  fireEvent.click(screen.getByRole('button', { name: 'dashboards.resultRows' }))
  for (const value of ['dashboards.filterTrue', 'dashboards.filterFalse', 'true', 'false']) {
    expect(screen.getByRole('cell', { name: value })).toBeVisible()
  }
  fireEvent.click(screen.getByRole('button', { name: 'workbench.chartCsvTitle' }))
  expect(mocks.csv).toHaveBeenCalledWith(expect.any(String), columns, [[true, 'true', 10], [false, 'false', 5]])
  expect(mocks.ask).toHaveBeenCalledTimes(1)
})

it('uses the field type for a driver returning boolean strings under a projected name', async () => {
  mocks.home = { homeKey: 'team' }
  mocks.shape.mockResolvedValue({ dataset: { columns: [{ name: 'paid', type: 'boolean' }], measures: [] } })
  mocks.ask.mockResolvedValue({ ...data, columns: ['is_paid', 'orders'], rows: [['true', 7], ['false', 2]], rowCount: 2 })
  render(wrap(<ChartCard inspectable panel={{ dataset: 'orders', question: { select: [
    { key: 'is_paid', expr: { kind: 'column', name: 'paid' } }, { key: 'orders', expr: { kind: 'call', fn: 'count' } },
  ] }, viz: { kind: 'bar', x: 'is_paid', y: 'orders' } }} />))
  await waitFor(() => expect(JSON.parse(screen.getByTestId('drawn').textContent!).labels)
    .toEqual(['dashboards.filterTrue', 'dashboards.filterFalse']))
  fireEvent.click(screen.getByRole('button', { name: 'dashboards.resultRows' }))
  expect(screen.getByRole('cell', { name: 'dashboards.filterFalse' })).toBeVisible()
})

it('keeps each visible result aligned with its own previous-period values', async () => {
  mocks.home = { homeKey: 'team' }
  const answer = { columns: ['region', 'count'], rows: [['North', 150], ['South', 30]], rowCount: 2, truncated: false, elapsedMs: 2 }
  mocks.compare.mockResolvedValue({ current: answer, previous: { yoy: [['North', 120], ['South', 20]] } })
  const panel: ChartPanel = { ...query, viz: { kind: 'table', compare: { timeField: 'day', kinds: ['yoy'], metrics: [{ key: 'count', good: 'up' }] } } }
  render(wrap(<ChartCard panel={panel} />))
  const row = await screen.findByRole('row', { name: /South/ })
  expect(row).toHaveTextContent('▲50.0%')
  expect(screen.getByRole('row', { name: /North/ })).toHaveTextContent('▲25.0%')
  expect(mocks.compare).toHaveBeenCalledTimes(1)
  expect(mocks.compare.mock.calls[0][2]).toBeUndefined()
})

it('distinguishes an incomplete comparison from a missing match and keeps the current values', async () => {
  mocks.home = { homeKey: 'team' }
  mocks.compare.mockResolvedValue({ current: data, unavailable: 'limit' })
  const panel: ChartPanel = { ...query, viz: { kind: 'table', compare: { timeField: 'day', kinds: ['yoy'], metrics: [{ key: 'amount', good: 'up' }] } } }
  render(wrap(<ChartCard panel={panel} />))
  expect(await screen.findByText('dashboards.compareLimit')).toBeVisible()
  expect(screen.getByRole('cell', { name: '5' })).toBeVisible()
  expect(screen.queryByText('dashboards.compareNoMatch')).toBeNull()
})

it('keeps live chart data and declarations separate for conversations in the same group', async () => {
  mocks.home = { homeKey: 'team' }
  const cache = client()
  const card = (id: string) => wrap(<ConversationChartScope.Provider value={id}><ChartCard panel={query} /></ConversationChartScope.Provider>, cache)
  const view = render(card('thread-one'))
  await waitFor(() => expect(mocks.ask).toHaveBeenLastCalledWith(expect.anything(), undefined, 'team', 'thread-one'))
  expect(mocks.shape).toHaveBeenLastCalledWith('orders', { group: 'team' }, 'thread-one')
  view.rerender(card('thread-two'))
  await waitFor(() => expect(mocks.ask).toHaveBeenLastCalledWith(expect.anything(), undefined, 'team', 'thread-two'))
  expect(mocks.shape).toHaveBeenLastCalledWith('orders', { group: 'team' }, 'thread-two')
  expect(cache.getQueryCache().findAll({ queryKey: ['chart'] })).toHaveLength(2)
})

it('removes the previous chart after access is revoked on refresh', async () => {
  mocks.home = { homeKey: 'team' }
  const cache = client()
  const card = (key: number) => wrap(<ConversationChartScope.Provider value="thread"><ChartCard panel={query} refreshKey={key} />
  </ConversationChartScope.Provider>, cache)
  const view = render(card(0))
  await screen.findByRole('table')
  mocks.ask.mockRejectedValueOnce(new ApiError(403, { code: 'dataset_unavailable', message: 'Outside analysis scope' }))
  view.rerender(card(1))
  await screen.findByText('Outside analysis scope')
  expect(screen.queryByRole('table')).toBeNull()
})

it('scatter uses viz.x/y and reports missing axes accurately', async () => {
  render(wrap(<ChartCard panel={{ data, viz: { kind: 'scatter', x: 'amount', y: 'cost' } }} />))
  await waitFor(() => expect(screen.getByTestId('drawn').textContent).toContain('"points":[[5,3]]'))
})

it.each([
  { x: 'region', y: 'sales' },
  { x: 'region', series: [{ key: 'sales', type: 'bar' as const }] },
])('renders unpartitioned area charts as filled lines even with legacy series', async (viz) => {
  const panel: ChartPanel = {
    data: { columns: ['region', 'sales'], rows: [['North', 10], ['South', 20]] },
    viz: { ...viz, kind: 'area' },
  }
  render(wrap(<ChartCard panel={panel} />))
  const chart = JSON.parse((await screen.findByTestId('drawn')).textContent ?? '')
  expect(chart).toMatchObject({ shape: 'cartesian', area: true, series: [{ type: 'line', values: [10, 20] }] })
})

it.each([
  { axis: ['East', 'West'], categories: true },
  { axis: ['2026-02-01T00:00:00Z', '2026-03-01T00:00:00Z'], categories: false },
  { axis: ['2026-02', '2026-03'], categories: false },
  { axis: ['10:00', '14:00'], categories: false },
  { axis: [2, 3], categories: false },
])('selects an axis legend for categorical bars only ($axis)', async ({ axis, categories }) => {
  render(wrap(<ChartCard panel={{
    data: { columns: ['group', 'sales'], rows: axis.map((value, i) => [value, i + 1]) },
    viz: { kind: 'bar', x: 'group', y: 'sales' },
  }} />))
  const chart = JSON.parse((await screen.findByTestId('drawn')).textContent ?? '')
  expect(chart.categoryLegend).toBe(categories)
})

it.each([
  { type: 'text', time: false, grain: undefined, label: '2026-01', categories: true },
  { type: 'text', time: true, grain: undefined, label: 'December', categories: false },
  { type: 'date', time: false, grain: undefined, label: 'December', categories: false },
  { type: 'text', time: false, grain: 'month', label: 'December', categories: false },
])('uses the modeled field and grain for $type ($time, $grain) even under an alias', async ({ type, time, grain, label, categories }) => {
  mocks.home = { homeKey: 'team' }
  mocks.shape.mockResolvedValue({ dataset: { columns: [{ name: 'source', type, time }], measures: [] } })
  mocks.ask.mockResolvedValue({ ...data, columns: ['axis', 'sales'], rows: [[label, 4]] })
  render(wrap(<ChartCard panel={{
    dataset: 'orders', question: { select: [
      { key: 'axis', expr: { kind: 'column', name: 'source', grain } }, { key: 'sales', expr: { kind: 'column', name: 'sales' } },
    ] },
    viz: { kind: 'bar', x: 'axis', y: 'sales' },
  }} />))
  await waitFor(() => expect(JSON.parse(screen.getByTestId('drawn').textContent ?? '').categoryLegend).toBe(categories))
})

it('keeps the full axis without creating a control for every row of a large answer', async () => {
  const rows = Array.from({ length: 501 }, (_, index) => ['City ' + index, index])
  render(wrap(<ChartCard panel={{ data: { columns: ['city', 'sales'], rows }, viz: { kind: 'bar', x: 'city', y: 'sales' } }} />))
  const chart = JSON.parse((await screen.findByTestId('drawn')).textContent ?? '')
  expect(chart.categoryLegend).toBe(false)
  expect(chart.labels).toHaveLength(501)
})

it('keeps all measures, their axes and missing cells in a split chart', async () => {
  const panel: ChartPanel = {
    data: { columns: ['region', 'channel', 'sales', 'orders'], rows: [['North', 'Direct', 30, 5], ['North', 'Partner', 10, 7], ['South', 'Direct', 20, 6]] },
    viz: { kind: 'bar', x: 'region', split: 'channel', stack: 'percent',
      series: [{ key: 'sales', type: 'bar' }, { key: 'orders', type: 'bar', axis: 'right' }],
    },
  }
  render(wrap(<ChartCard panel={panel} />))
  const chart = JSON.parse((await screen.findByTestId('drawn')).textContent ?? '')
  expect(chart).toMatchObject({ labels: ['North', 'South'], stack: 'percent', series: [
    { name: 'sales · Direct', axis: 'left', stackGroup: 'sales', values: [30, 20] },
    { name: 'sales · Partner', axis: 'left', stackGroup: 'sales', values: [10, null] },
    { name: 'orders · Direct', axis: 'right', stackGroup: 'orders', values: [5, 6] },
    { name: 'orders · Partner', axis: 'right', stackGroup: 'orders', values: [7, null] },
  ] })
})

it('shows all results when multiple records would occupy the same chart cell', () => {
  render(wrap(<ChartCard panel={{
    data: { columns: ['region', 'channel', 'month', 'rate'], rows: [['North', 'Direct', 'Jan', 0.5], ['North', 'Direct', 'Feb', 0.4]] },
    viz: { kind: 'bar', x: 'region', split: 'channel', y: 'rate' },
  }} />))
  expect(screen.getByText('workbench.chartDuplicateGroups')).toBeVisible()
  expect(screen.getByRole('table')).toHaveTextContent('Jan')
  expect(screen.getByRole('table')).toHaveTextContent('Feb')
  expect(screen.queryByTestId('drawn')).not.toBeInTheDocument()
})

it('plots distinct times even when their compact labels look the same', async () => {
  const first = '2026-12-09T10:00:01Z'
  const second = '2026-12-09T10:00:45Z'
  const repeatedSummer = '2026-11-01T01:00:00-04:00'
  const repeatedWinter = '2026-11-01T01:00:00-05:00'
  const panel: ChartPanel = {
    data: {
      columns: ['time', 'region', 'events'],
      rows: [[first, 'East', 1], [second, 'East', 2], [repeatedSummer, 'East', 3], [repeatedWinter, 'East', 4],
        ['2026-12-09T11:00:00Z', 'East', 5]],
    },
    viz: { kind: 'bar', x: 'time', split: 'region', y: 'events' },
  }
  render(wrap(<ChartCard panel={panel} />))
  expect(screen.queryByText('workbench.chartDuplicateGroups')).toBeNull()
  const chart = JSON.parse((await screen.findByTestId('drawn')).textContent ?? '')
  expect(chart).toMatchObject({
    labels: [first, second, repeatedSummer, repeatedWinter, '2026-12-09 11:00'],
    series: [{ name: 'East', values: [1, 2, 3, 4, 5] }],
  })
})

it('preserves separate pivot columns for two timestamps in the same minute', () => {
  const first = '2026-12-09T10:00:01.125Z'
  const second = '2026-12-09T10:00:01.375Z'
  render(wrap(<ChartCard panel={{
    data: { columns: ['region', 'time', 'events'], rows: [['East', first, 11], ['East', second, 22]] },
    viz: { kind: 'pivot', x: 'region', split: 'time', y: 'events' },
  }} />))
  expect(screen.getByRole('columnheader', { name: first })).toBeVisible()
  expect(screen.getByRole('columnheader', { name: second })).toBeVisible()
  expect(screen.getByRole('row', { name: /East/ })).toHaveTextContent('1122')
})

it('pivot headers align with column-major cells and list multiple measures in order under each category', () => {
  render(wrap(<ChartCard panel={{ data: { columns: ['region', 'channel', 'sales', 'cost'], rows: [['A', 'Web', 10, 3], ['A', 'App', 20, 7]] },
    viz: { kind: 'pivot', x: 'region', split: 'channel', series: [{ key: 'sales', type: 'bar' }, { key: 'cost', type: 'bar' }] } }} />))
  const rows = document.querySelectorAll('thead tr')
  expect(rows[0].textContent).toBe('WebApp')
  expect(rows[1].textContent).toBe('salescostsalescost')
  expect(Array.from(document.querySelectorAll('tbody td')).map((one) => one.textContent)).toEqual(['10', '3', '20', '7'])
})

it('rejects invalid external answers before they enter the renderer', () => {
  expect(() => validateAnswer({ ...data, rows: [null] })).toThrow()
  expect(() => validateAnswer({ ...data, rows: [[5, {}]] })).toThrow()
  expect(() => validateAnswer({ ...data, rows: [[5]] })).toThrow()
  expect(() => validateAnswer({ ...data, elapsedMs: '2' })).toThrow()
  expect(() => validateAnswer(data)).not.toThrow()
})

it('SQL does not carry external conditions ignored by the backend', async () => {
  mocks.home = { homeKey: 'team' }
  await act(async () => { render(wrap(<ChartCard panel={{ sql: 'select 1', viz: { kind: 'table' } }} />)) })
  await waitFor(() => expect(mocks.ask).toHaveBeenCalledWith('select 1', 'team', undefined))
})

it('forwards each chart fence domain and does not reuse answers across domains', async () => {
  mocks.home = { homeKey: 'team' }
  const panel = (domainId: string) => {
    const chart = parseChartSpec(JSON.stringify({ sql: 'select amount from orders', domainId }))
    if (!chart.ok) throw new Error('Expected chart with a data domain')
    return chart.spec.panels[0]
  }
  const cache = client()
  const view = render(wrap(<ChartCard panel={panel('sales')} />, cache))
  await waitFor(() => expect(mocks.ask).toHaveBeenCalledWith('select amount from orders', 'team', 'sales'))
  view.rerender(wrap(<ChartCard panel={panel('growth')} />, cache))
  await waitFor(() => expect(mocks.ask).toHaveBeenCalledWith('select amount from orders', 'team', 'growth'))
})
