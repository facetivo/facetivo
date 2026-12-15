import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import { beforeEach, expect, it, vi } from 'vitest'
import type { Dashboard, DatasetColumnShape } from '@console/types'
import { ThemeProvider } from '@console/state/theme'
import type { ComponentProps } from 'react'
import type ChartCard from '../../../chart-spec/render/ChartCard'
import { ROW_COUNT } from '../../../chart-spec/model/field'
import { dashboardDrafts } from '../../../state/dashboardDraft'
import { buildQuestion, DISTINCT_COUNT, emptyForm, figure } from '../model/dashboard'
import { ExplorePage } from './ExplorePage'

const mocks = vi.hoisted(() => ({ dashboard: vi.fn(), datasets: vi.fn(), shape: vi.fn(), values: vi.fn(), keys: vi.fn(), chart: vi.fn(),
  width: 1440, observers: new Set<(entries: Array<{ contentRect: { width: number } }>) => void>(),
}))
vi.mock('@console/lib/analytics', () => ({ press: () => {} }))
vi.mock('@console/lib/api', () => ({ workbenchApi: {
  dashboard: mocks.dashboard, listDatasets: mocks.datasets, datasetShape: mocks.shape,
  listColumnValues: mocks.values, listMapKeys: mocks.keys,
} }))
vi.mock('@console/i18n', () => ({ useI18n: () => ({ locale: 'en', t: (key: string, args?: { name?: string }) =>
  (key.startsWith('dashboards.array') || key === 'dashboards.addFieldNamed') && args?.name ? `${key} ${args.name}` : key, fieldText: () => ({}) }) }))
vi.mock('../../../state/space', () => ({ useSpace: () => ({ homeKey: '', href: (path: string) => `/s/me${path}` }) }))
vi.mock('../../../chart-spec/render/ChartCard', () => ({
  default: (props: ComponentProps<typeof ChartCard>) => { mocks.chart(props); return <div data-testid="preview-result">Preview</div> },
}))

const form = { ...emptyForm('orders'), title: 'Regional totals', rows: ['region'], measures: ['sum:amount'],
  filters: [{ field: 'region', op: 'eq' as const, values: ['east'] }] }
const board: Dashboard = { id: 'explore-test', slug: 'explore-test', name: 'Board', description: '',
  version: 3, createdBy: 'owner', createdAt: '2026-11-01', updatedAt: '2026-11-01',
  body: { grid: { columns: 12, rowHeight: 32, gap: 12 }, panels: [{ id: 'panel', title: form.title, dataset: form.dataset, question: buildQuestion(form), viz: figure(form), filters: form.filters, x: 0, y: 0, w: 6, h: 7 }] } }

function mount(panel = true) {
  const router = createMemoryRouter([
    { path: '/s/me/dashboard/:id/explore/:panelId?', element: <ExplorePage /> },
    { path: '/s/me/dashboard/:id', element: <h1>Dashboard draft</h1> },
  ], { initialEntries: [`/s/me/dashboard/explore-test/explore${panel ? '/panel' : ''}`] })
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ThemeProvider><RouterProvider router={router} /></ThemeProvider></QueryClientProvider>)
}

const partitionTime: DatasetColumnShape = { name: 'partition_time', type: 'number', show: true, filter: true, aggregate: false,
  time: true, format: { kind: 'layout', layout: '2006010215' } }

function temporalPanel(rows: string[], sqlFunctions?: { name: string; signature: string }[],
  column = partitionTime, values = ['2026-12-08', '2026-12-09']) {
  const source = { ...emptyForm('orders'), rows, measures: [ROW_COUNT], filters: [
    { field: column.name, op: 'range' as const, values },
  ] }
  const panel = { ...board.body.panels[0], question: buildQuestion(source), viz: figure(source), filters: source.filters }
  mocks.dashboard.mockResolvedValue({ dashboard: { ...board, body: { ...board.body, panels: [panel] } } })
  mocks.shape.mockResolvedValue({ sqlFunctions, dataset: { slug: 'orders', name: 'Orders', defaultLocale: 'en',
    resultMode: 'aggregate', measures: [], columns: [column] } })
  return panel
}

it('only offers time bucketing when the dataset supports it and keeps relative filters on local tables', async () => {
  const user = userEvent.setup()
  temporalPanel([partitionTime.name], [{ name: 'count', signature: 'count(*)' }])
  mount()
  await screen.findByTestId('preview-result')
  const canvas = within(document.getElementById('wb-explore-preview')!)
  await user.click(await canvas.findByRole('button', { name: partitionTime.name }))
  expect(screen.queryByRole('menuitemradio', { name: 'dashboards.grainHour' })).toBeNull()
  await user.keyboard('{Escape}')
  const filters = within(screen.getByRole('group', { name: 'dashboards.conditions' }))
  await user.click(filters.getByRole('button', { name: /partition_time/ }))
  const dialog = within(screen.getByRole('dialog', { name: 'dashboards.editCondition' }))
  await user.selectOptions(dialog.getByRole('combobox', { name: 'dashboards.filterOp' }), 'last')
  expect(dialog.queryByText('dashboards.lastSpan')).toBeNull()
  expect(dialog.queryByRole('option', { name: 'dashboards.lastWeek' })).toBeNull()
  const count = dialog.getByRole('spinbutton', { name: 'dashboards.recentCount' })
  const unit = dialog.getByRole('combobox', { name: 'dashboards.recentUnit' })
  expect(count).toHaveValue(7)
  expect(unit).toHaveValue('d')
  await user.clear(count)
  expect(dialog.getByRole('button', { name: 'dashboards.apply' })).toBeDisabled()
  await user.type(count, '36')
  await user.selectOptions(unit, 'h')
  await user.click(dialog.getByRole('button', { name: 'dashboards.apply' }))
  expect(mocks.chart.mock.calls.at(-1)?.[0].fixedFilters).toEqual([{ field: 'partition_time', op: 'last', values: ['now-36h'] }])
  await user.click(filters.getByRole('button', { name: /partition_time/ }))
  expect(screen.getByRole('spinbutton', { name: 'dashboards.recentCount' })).toHaveValue(36)
  expect(screen.getByRole('combobox', { name: 'dashboards.recentUnit' })).toHaveValue('h')
})

it('keeps a saved time grain intact and lets local-table panels remove it explicitly', async () => {
  const user = userEvent.setup()
  const panel = temporalPanel([`${partitionTime.name}@hour`], [{ name: 'count', signature: 'count(*)' }])
  mount()
  await screen.findByTestId('preview-result')
  expect(mocks.chart.mock.calls.at(-1)?.[0].panel.question).toEqual(panel.question)
  const canvas = within(document.getElementById('wb-explore-preview')!)
  await user.click(await canvas.findByRole('button', { name: partitionTime.name }))
  expect(screen.queryByRole('menuitemradio', { name: 'dashboards.grainHour' })).toBeNull()
  await user.click(screen.getByRole('menuitemradio', { name: 'dashboards.grainRaw' }))
  expect(mocks.chart.mock.calls.at(-1)?.[0].panel.question.select[0].expr).toEqual({ kind: 'column', name: partitionTime.name })
})

it('offers hourly buckets on datasets that can truncate time', async () => {
  const user = userEvent.setup()
  temporalPanel([partitionTime.name], [{ name: 'date_trunc', signature: 'date_trunc(grain, time)' }])
  mount()
  await screen.findByTestId('preview-result')
  const canvas = within(document.getElementById('wb-explore-preview')!)
  await user.click(await canvas.findByRole('button', { name: partitionTime.name }))
  await user.click(screen.getByRole('menuitemradio', { name: 'dashboards.grainHour' }))
  expect(mocks.chart.mock.calls.at(-1)?.[0].panel.question.select[0].expr).toEqual({ kind: 'column', name: partitionTime.name, grain: 'hour' })
})

it('keeps a saved day bound until edited and accepts a timed start within a whole-day end', async () => {
  const user = userEvent.setup()
  const panel = temporalPanel([partitionTime.name])
  mount()
  await screen.findByTestId('preview-result')
  const openCondition = async () => {
    const filters = within(screen.getByRole('group', { name: 'dashboards.conditions' }))
    await user.click(filters.getByRole('button', { name: /partition_time/ }))
    return within(screen.getByRole('dialog', { name: 'dashboards.editCondition' }))
  }

  let dialog = await openCondition()
  expect(dialog.getByLabelText('dashboards.from', { selector: 'input' })).toHaveValue('2026-12-08')
  expect(dialog.getByLabelText('dashboards.to', { selector: 'input' })).toHaveValue('2026-12-09')
  await user.click(dialog.getByRole('checkbox', { name: 'dashboards.to · dashboards.filterIncludeTime' }))
  expect(dialog.getByText('dashboards.filterWholeDayPending')).toBeVisible()
  await user.click(dialog.getByRole('button', { name: 'dashboards.apply' }))
  expect(mocks.chart.mock.calls.at(-1)?.[0].fixedFilters).toEqual(panel.filters)

  dialog = await openCondition()
  await user.click(dialog.getByRole('checkbox', { name: 'dashboards.from · dashboards.filterIncludeTime' }))
  const from = dialog.getByLabelText('dashboards.from', { selector: 'input' })
  expect(from).toHaveAttribute('type', 'datetime-local')
  fireEvent.change(from, { target: { value: '2026-12-09T06:00' } })
  await user.click(dialog.getByRole('button', { name: 'dashboards.apply' }))
  expect(mocks.chart.mock.calls.at(-1)?.[0].fixedFilters).toEqual([
    { field: partitionTime.name, op: 'range', values: ['2026-12-09T06:00', '2026-12-09'] },
  ])
})

it('retains saved native timestamp offsets and leaves ordering to the backend', async () => {
  const user = userEvent.setup()
  const column: DatasetColumnShape = { ...partitionTime, type: 'instant', format: undefined }
  const values = ['2026-12-09T09:00:00+08:00', '2026-12-09T02:00:00Z']
  const panel = temporalPanel([column.name], undefined, column, values)
  mount()
  await screen.findByTestId('preview-result')
  const filters = within(screen.getByRole('group', { name: 'dashboards.conditions' }))
  await user.click(filters.getByRole('button', { name: /partition_time/ }))
  const dialog = within(screen.getByRole('dialog', { name: 'dashboards.editCondition' }))
  expect(dialog.getByLabelText('dashboards.from', { selector: 'input' })).toHaveValue(values[0])
  expect(dialog.getByLabelText('dashboards.to', { selector: 'input' })).toHaveValue(values[1])
  await user.click(dialog.getByRole('button', { name: 'dashboards.apply' }))
  expect(screen.queryByRole('dialog', { name: 'dashboards.editCondition' })).toBeNull()
  expect(mocks.chart.mock.calls.at(-1)?.[0].fixedFilters).toEqual(panel.filters)
})

const panelTitle = () => within(screen.getByRole('group', { name: 'dashboards.panelTitle' })).getByRole('textbox', { name: 'English' })

beforeEach(() => {
  localStorage.removeItem('wb.pane.explore.config')
  localStorage.removeItem('wb.dashboard.skip-multiple-array-warning')
  mocks.width = 1440
  mocks.keys.mockReset()
  mocks.observers.clear()
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: 1440 })
  vi.stubGlobal('PointerEvent', class extends MouseEvent { pointerId = 1 })
  vi.stubGlobal('ResizeObserver', class {
    constructor(private callback: (entries: Array<{ contentRect: { width: number } }>) => void) {}
    observe() { mocks.observers.add(this.callback); this.callback([{ contentRect: { width: mocks.width } }]) }
    disconnect() { mocks.observers.delete(this.callback) }
  })
  dashboardDrafts.clear('', board.id)
  dashboardDrafts.clearPanel('', board.id, 'panel')
  dashboardDrafts.clearPanel('', board.id, 'new')
  mocks.dashboard.mockResolvedValue({ dashboard: board })
  mocks.datasets.mockResolvedValue({ items: [{ slug: 'orders', name: 'Orders', canQuery: true }, { slug: 'denied', name: 'Denied', canQuery: false }], total: 2 })
  mocks.shape.mockResolvedValue({ dataset: { slug: 'orders', name: 'Orders', defaultLocale: 'en', measures: [], columns: [
    { name: 'region', type: 'text', show: true, filter: true, aggregate: false, time: false },
    { name: 'amount', type: 'number', show: true, filter: true, aggregate: true, time: false },
  ] } })
  mocks.values.mockResolvedValue({ rows: [['east'], ['west']] })
})

it('searches measures and raw columns separately and waits for an explicit aggregation', async () => {
  const user = userEvent.setup()
  const { dataset } = await mocks.shape()
  const id = { ...dataset.columns[1], name: 'advertiser_id', labels: { en: 'Advertiser ID' } }
  mocks.shape.mockResolvedValue({ dataset: { ...dataset, columns: [...dataset.columns, id],
    measures: [{ name: 'advertisers', labels: { en: 'Advertiser ID' } }],
  } })
  mount()
  await screen.findByTestId('preview-result')
  const trigger = await screen.findByRole('button', { name: 'dashboards.addMeasureHint' })
  await user.click(trigger)
  const search = () => screen.getByRole('combobox', { name: 'dashboards.searchMeasures' })
  expect(search()).toHaveFocus()
  await user.type(search(), 'Advertiser ID')
  expect(screen.getAllByRole('option', { name: 'Advertiser ID' })).toHaveLength(2)
  expect(screen.getByText('dashboards.aggregateFields')).toBeVisible()
  await user.clear(search())
  await user.type(search(), 'ADVERTISER_ID')
  expect(within(screen.getByRole('listbox')).getAllByRole('option')).toHaveLength(1)
  await user.keyboard('{Enter}')
  expect(within(screen.getByRole('listbox')).queryByRole('option', { selected: true })).toBeNull()
  expect(screen.getByRole('option', { name: 'dashboards.aggregateCountDistinct' })).toBeVisible()
  await user.keyboard('{Escape}')
  expect(search()).toHaveValue('ADVERTISER_ID')
  await user.keyboard('{Escape}')
  expect(trigger).toHaveFocus()
  expect(dashboardDrafts.getPanel('', board.id, 'panel')).toBeNull()
  await user.click(trigger)
  await user.type(search(), 'advertiser_id')
  await user.keyboard('{Enter}')
  await user.click(screen.getByRole('option', { name: 'dashboards.aggregateCountDistinct' }))
  const last = () => dashboardDrafts.getPanel('', board.id, 'panel')?.form.measures
  expect(last()).toEqual(['sum:amount', 'count distinct:advertiser_id'])
  expect(mocks.chart.mock.calls.at(-1)?.[0].panel.question.select.at(-1).expr).toEqual({
    kind: 'call', fn: 'count', distinct: true, args: [{ kind: 'column', name: 'advertiser_id' }],
  })
  await user.click(trigger)
  await user.type(search(), 'advertisers')
  await user.keyboard('{Enter}')
  expect(last()).toEqual(['sum:amount', 'count distinct:advertiser_id', 'advertisers'])
  expect(screen.queryByRole('listbox')).toBeNull()
})

it('offers only supported methods via sidebar and drag and drops without modifying the draft on cancel', async () => {
  const user = userEvent.setup()
  const { dataset } = await mocks.shape()
  mocks.shape.mockResolvedValue({ dataset: { ...dataset, columns: [...dataset.columns, { ...dataset.columns[1], name: 'cost' }] },
    sqlFunctions: [{ name: 'avg' }, { name: 'count' }] })
  mount()
  await screen.findByTestId('preview-result')
  const catalog = within(screen.getByRole('group', { name: 'datasets.flagAggregatable' }))
  await user.click(catalog.getByRole('button', { name: 'datasets.flagAggregatable' }))
  const cost = catalog.getByRole('button', { name: 'cost' })
  const trigger = catalog.getByRole('button', { name: 'dashboards.addFieldNamed cost' })
  await user.click(trigger)
  expect(screen.queryByRole('option', { name: 'dashboards.aggregateSum' })).toBeNull()
  expect(screen.getByRole('option', { name: 'dashboards.aggregateAvg' })).toBeVisible()
  expect(screen.queryByRole('option', { name: 'P90' })).toBeNull()
  await user.keyboard('{Escape}')
  expect(trigger).toHaveFocus()
  const slot = screen.getByText('dashboards.measure', { exact: true }).parentElement!
  fireEvent.dragStart(cost)
  fireEvent.drop(slot)
  fireEvent.dragEnd(cost)
  expect(dashboardDrafts.getPanel('', board.id, 'panel')).toBeNull()
  await user.keyboard('{ArrowDown}{Enter}')
  expect(dashboardDrafts.getPanel('', board.id, 'panel')?.form.measures).toEqual(['sum:amount', 'avg:cost'])
  await user.keyboard('{Control>}z{/Control}')
  expect(mocks.chart.mock.calls.at(-1)?.[0].panel.question).toEqual(buildQuestion(form))
})

it('shows declared actions and date controls while keeping calendar fields out of numeric aggregations', async () => {
  const user = userEvent.setup()
  const date = { ...partitionTime, type: 'date', format: undefined, aggregate: true }
  temporalPanel([date.name], undefined, date)
  mount()
  const dimensions = within(await screen.findByRole('group', { name: 'datasets.flagDimension' }))
  await user.click(await dimensions.findByRole('button', { name: date.name }))
  const details = within(screen.getByRole('dialog', { name: 'datasets.fieldProperties' }))
  expect(details.getByText('datasets.fieldUsage')).toBeVisible()
  expect(details.getAllByRole('listitem').map((action) => action.textContent)).toEqual([
    'datasets.useGroup', 'datasets.useFilter', 'datasets.useCount', 'datasets.useTime',
  ])
  await user.keyboard('{Escape}')
  await user.click(screen.getByRole('button', { name: 'dashboards.addMeasureHint' }))
  await user.click(screen.getByRole('option', { name: date.name }))
  expect(within(screen.getByRole('listbox')).getAllByRole('option').map((option) => option.textContent)).toEqual([
    'dashboards.aggregateCount', 'dashboards.aggregateCountDistinct',
  ])
  await user.keyboard('{Escape}{Escape}')
  const filters = within(screen.getByRole('group', { name: 'dashboards.conditions' }))
  await user.click(filters.getByRole('button', { name: /partition_time/ }))
  await user.selectOptions(screen.getByRole('combobox', { name: 'dashboards.filterOp' }), 'last')
  expect(screen.queryByRole('option', { name: 'dashboards.recentHours' })).toBeNull()
  expect(screen.getAllByRole('spinbutton', { name: 'dashboards.recentCount' })).toHaveLength(1)
})

it('adds a second aggregation, changes its mark and axis, and undoes each independently', async () => {
  const user = userEvent.setup()
  mount()
  await user.click(await screen.findByRole('button', { name: 'dashboards.addAggregation' }))
  await user.click(screen.getByRole('menuitem', { name: 'P95' }))
  const last = () => mocks.chart.mock.calls.at(-1)?.[0].panel
  expect(last().question.select.map((one: { key: string }) => one.key)).toEqual(['region', 'sum_amount', 'p95_amount'])
  const series = within(document.querySelectorAll<HTMLElement>('.wb-explore-series')[1])
  series.getByRole('radio', { name: 'dashboards.chartBar' }).focus()
  await user.keyboard('{ArrowRight}')
  expect(series.getByRole('radio', { name: 'dashboards.chartLine' })).toHaveFocus()
  await user.click(series.getByRole('radio', { name: 'dashboards.axisRight' }))
  expect(last().viz.series[1]).toEqual({ key: 'p95_amount', type: 'line', axis: 'right' })
  await user.keyboard('{Control>}z{/Control}')
  expect(last().viz.series[1]).toMatchObject({ type: 'line', axis: 'left' })
  await user.keyboard('{Control>}{Shift>}z{/Shift}{/Control}')
  expect(last().viz.series[1]).toMatchObject({ type: 'line', axis: 'right' })
  expect(dashboardDrafts.getPanel('', board.id, 'panel')?.form.seriesTypes).toEqual({ p95_amount: 'line' })
})

it('leaves native undo in the title input and coalesces a burst of typing in panel history', async () => {
  const user = userEvent.setup()
  mount()
  await user.click(await screen.findByRole('tab', { name: 'dashboards.tabContent' }))
  const input = panelTitle()
  await user.type(input, ' by month')
  expect(fireEvent.keyDown(input, { key: 'z', ctrlKey: true })).toBe(true)
  expect(input).toHaveValue('Regional totals by month')
  await user.click(screen.getByRole('button', { name: 'dashboards.undo' }))
  expect(panelTitle()).toHaveValue(form.title)
  expect(screen.getByRole('button', { name: 'dashboards.undo' })).toBeDisabled()
})

it('switches configuration tabs with the keyboard while preserving the title draft', async () => {
  const user = userEvent.setup()
  mount()
  const tabs = await screen.findByRole('tablist', { name: 'dashboards.mobileConfig' })
  const chart = within(tabs).getByRole('tab', { name: 'dashboards.tabChart' })
  await user.click(chart)
  const shapes = screen.getByRole('radiogroup', { name: 'dashboards.chartType' })
  expect(within(shapes).getByRole('radio', { name: 'dashboards.chartBar' })).toBeChecked()
  await user.keyboard('{ArrowRight}')
  expect(within(tabs).getByRole('tab', { name: 'dashboards.tabContent' }).getAttribute('aria-selected')).toBe('true')
  const title = panelTitle()
  await user.clear(title)
  await user.type(title, 'New panel title')
  await user.click(chart)
  expect(within(tabs).getByRole('tab', { name: 'dashboards.tabChart' }).getAttribute('aria-selected')).toBe('true')
  await user.keyboard('{End}')
  expect(within(tabs).getByRole('tab', { name: 'dashboards.tabStyle' }).getAttribute('aria-selected')).toBe('true')
  await user.click(within(tabs).getByRole('tab', { name: 'dashboards.tabContent' }))
  expect((panelTitle() as HTMLInputElement).value).toBe('New panel title')
  expect(dashboardDrafts.getPanel('', board.id, 'panel')?.form.title).toEqual({ en: 'New panel title', zh: form.title })
})

it('keeps generated box plot labels editable without carrying an assumed sum into another chart', async () => {
  const user = userEvent.setup()
  const { dataset } = await mocks.shape()
  mocks.shape.mockResolvedValue({ dataset: { ...dataset, resultMode: 'aggregate' } })
  const box = { ...form, kind: 'boxplot' as const, measures: ['col:amount'] }
  const question = buildQuestion(box)
  const panel = { ...board.body.panels[0], question, viz: figure(box) }
  mocks.dashboard.mockResolvedValue({ dashboard: { ...board, body: { ...board.body, panels: [panel] } } })
  mount()
  await screen.findByTestId('preview-result')
  await user.click(await screen.findByRole('tab', { name: 'dashboards.tabContent' }))
  const more = within(screen.getByText('dashboards.outputNames').closest('section')!)
  const names = more.getAllByRole('button')
  expect(names).toHaveLength(4)
  await user.click(names[0])
  const rename = within(screen.getByRole('dialog', { name: 'dashboards.renameField' }))
  await user.type(rename.getByRole('textbox', { name: 'English' }), 'Minimum')
  await user.click(rename.getByRole('button', { name: 'dashboards.apply' }))
  const draft = () => dashboardDrafts.getPanel('', board.id, 'panel')?.form
  expect(draft()?.labels).toEqual({ [question.select[1].key]: { en: 'Minimum' } })
  expect(mocks.chart.mock.calls.at(-1)?.[0].panel.question).toEqual(question)

  await user.click(screen.getByRole('tab', { name: 'dashboards.tabChart' }))
  const shapes = within(screen.getByRole('radiogroup', { name: 'dashboards.chartType' }))
  await user.click(shapes.getByRole('radio', { name: 'dashboards.chartLine' }))
  expect(draft()?.measures).toEqual([])
  expect(screen.queryByTestId('preview-result')).toBeNull()
  await user.click(screen.getByRole('button', { name: 'dashboards.moreChartTypes' }))
  const picker = within(screen.getByRole('dialog', { name: 'dashboards.chartType' }))
  await user.click(picker.getByRole('radio', { name: 'dashboards.chartBoxplot' }))
  await user.click(picker.getByRole('button', { name: 'dashboards.apply' }))
  await user.click(screen.getByRole('tab', { name: 'dashboards.tabContent' }))
  expect(screen.queryByText('dashboards.outputNames')).toBeNull()
  await user.click(screen.getByRole('button', { name: 'dashboards.addMeasureHint' }))
  await user.click(screen.getByRole('option', { name: 'amount' }))
  expect(draft()?.measures).toEqual(['col:amount'])
  expect(mocks.chart.mock.calls.at(-1)?.[0].panel.question).toEqual(question)
})

it('changes the preview shape without dropping compatible fields and filters', async () => {
  const user = userEvent.setup()
  mount()
  await screen.findByTestId('preview-result')
  const shapes = await screen.findByRole('radiogroup', { name: 'dashboards.chartType' })
  within(shapes).getByRole('radio', { name: 'dashboards.chartBar' }).focus()
  await user.keyboard('{ArrowRight}')
  expect(within(shapes).getByRole('radio', { name: 'dashboards.chartLine' })).toBeChecked()
  expect(mocks.chart.mock.calls.at(-1)?.[0]).toMatchObject({
    panel: { viz: { kind: 'line' }, question: buildQuestion(form) },
    fixedFilters: form.filters,
  })
})

it('edits text and style on an Agent-built table without rewriting its query or drawing bindings', async () => {
  const question = {
    select: [{ key: 'market', expr: { kind: 'column' as const, name: 'region' } },
      { key: 'revenue', expr: { kind: 'column' as const, name: 'amount' } }],
    order: [{ expr: { kind: 'column' as const, name: 'region' } },
      { expr: { kind: 'column' as const, name: 'amount' }, desc: true }],
  }
  const viz = { kind: 'table' as const }
  const nativePanel = { ...board.body.panels[0], question, viz }
  mocks.dashboard.mockResolvedValue({ dashboard: { ...board, body: { ...board.body, panels: [nativePanel] } } })
  const user = userEvent.setup()
  mount()
  const tabs = await screen.findByRole('tablist', { name: 'dashboards.mobileConfig' })
  await user.click(within(tabs).getByRole('tab', { name: 'dashboards.tabContent' }))
  await user.clear(panelTitle())
  await user.type(panelTitle(), 'Recent sales')
  await user.click(screen.getByRole('button', { name: 'dashboards.savePanel' }))
  expect(dashboardDrafts.get('', board.id)?.body.panels[0]).toMatchObject({ question, viz, title: { en: 'Recent sales' } })
})

it('opens the complete chart picker without changing the preview until applied', async () => {
  const user = userEvent.setup()
  mount()
  const quick = within(await screen.findByRole('radiogroup', { name: 'dashboards.chartType' }))
  expect(quick.getAllByRole('radio')).toHaveLength(6)
  const more = screen.getByRole('button', { name: 'dashboards.moreChartTypes' })
  await user.click(more)
  const picker = () => within(screen.getByRole('dialog', { name: 'dashboards.chartType' }))
  expect(picker().getAllByRole('radio')).toHaveLength(18)
  await waitFor(() => expect(picker().getByRole('radio', { name: 'dashboards.chartScatter' })).toBeDisabled())
  await user.click(picker().getByRole('radio', { name: 'dashboards.chartRadar' }))
  expect(mocks.chart.mock.calls.at(-1)?.[0].panel.viz.kind).toBe('bar')
  await user.keyboard('{Escape}')
  expect(more).toHaveFocus()
  await user.click(more)
  expect(picker().getByRole('radio', { name: 'dashboards.chartBar' })).toBeChecked()
  await user.click(picker().getByRole('radio', { name: 'dashboards.chartRadar' }))
  await user.click(picker().getByRole('button', { name: 'dashboards.apply' }))
  expect(quick.getAllByRole('radio')).toHaveLength(6)
  expect(quick.getByRole('radio', { name: 'dashboards.chartRadar' })).toBeChecked()
  expect(mocks.chart.mock.calls.at(-1)?.[0].panel.viz.kind).toBe('radar')
})

it('discloses optional columns explicitly and keeps configured or required columns visible', async () => {
  const user = userEvent.setup()
  mount()
  await screen.findByTestId('preview-result')
  const split = await screen.findByRole('button', { name: 'dashboards.splitByDimension' })
  expect(split).toHaveAttribute('aria-expanded', 'false')
  expect(screen.queryByRole('group', { name: 'dashboards.columns' })).toBeNull()
  await user.click(split)
  expect(split).toHaveAttribute('aria-expanded', 'true')
  const columns = () => within(screen.getByRole('group', { name: 'dashboards.columns' }))
  await user.click(split)
  expect(split).toHaveAttribute('aria-expanded', 'false')
  expect(dashboardDrafts.getPanel('', board.id, 'panel')).toBeNull()
  await user.click(split)
  await user.click(columns().getByRole('button', { name: 'dashboards.chooseSplitDimension' }))
  await user.type(screen.getByRole('combobox', { name: 'dashboards.searchFields' }), 'AMO')
  await user.click(screen.getByRole('option', { name: 'amount' }))
  expect(screen.queryByRole('button', { name: 'dashboards.splitByDimension' })).toBeNull()
  expect(dashboardDrafts.getPanel('', board.id, 'panel')?.form.columns).toEqual(['amount'])
  await waitFor(() => expect(columns().getByRole('button', { name: 'amount' })).toHaveFocus())

  await user.click(screen.getByRole('button', { name: 'dashboards.moreChartTypes' }))
  const picker = within(screen.getByRole('dialog', { name: 'dashboards.chartType' }))
  await user.click(picker.getByRole('radio', { name: 'dashboards.chartPivot' }))
  await user.click(picker.getByRole('button', { name: 'dashboards.apply' }))
  await user.click(columns().getByRole('button', { name: 'dashboards.remove' }))
  expect(columns().getByRole('button', { name: 'dashboards.chooseSplitDimension' })).toBeVisible()
  expect(screen.queryByRole('button', { name: 'dashboards.splitByDimension' })).toBeNull()
})

it('omits unavailable split and comparison controls, and describes output by field and operation', async () => {
  const user = userEvent.setup()
  mocks.shape.mockResolvedValueOnce({ dataset: { slug: 'orders', name: 'Orders', defaultLocale: 'en', measures: [], columns: [
    { name: 'region', labels: { en: 'Sales region' }, type: 'text', show: true, filter: true, aggregate: false, time: false },
    { name: 'amount', labels: { en: 'Amount in USD' }, type: 'number', show: false, filter: true, aggregate: true, time: false },
  ] } })
  mount()
  const catalog = within(await screen.findByRole('group', { name: 'datasets.flagDimension' }))
  expect(await catalog.findByRole('button', { name: 'Sales region' })).toBeVisible()
  expect(screen.queryByRole('button', { name: 'dashboards.splitByDimension' })).toBeNull()

  await user.click(screen.getByRole('tab', { name: 'dashboards.tabContent' }))
  expect(screen.queryByText('dashboards.compare', { exact: true })).toBeNull()
  const aggregate = screen.getByRole('button', { name: 'Sum · Amount in USD' })
  expect(aggregate).toHaveAttribute('title', 'Sum · Amount in USD')
  await user.click(aggregate)
  const field = screen.getByRole('dialog', { name: 'Sum · Amount in USD' })
  expect(within(field).queryByText('sum_amount', { exact: true })).toBeNull()
})

it('renames selected dimensions and aggregates in both languages without changing the query', async () => {
  const user = userEvent.setup()
  const [panel] = board.body.panels
  mocks.dashboard.mockResolvedValue({ dashboard: { ...board, body: { ...board.body, panels: [
    { ...panel, labels: { region: { EN: 'Region', zh: '地区', ja: '地域' } } },
  ] } } })
  mount()
  await screen.findByTestId('preview-result')
  const canvas = within(document.getElementById('wb-explore-preview')!)
  const openRename = async (field: string) => {
    await user.click(canvas.getByRole('button', { name: field }))
    await user.click(screen.getByRole('menuitem', { name: 'dashboards.renameField' }))
    return within(screen.getByRole('dialog', { name: 'dashboards.renameField' }))
  }
  const rename = async (field: string, name: string, chinese?: string) => {
    const dialog = await openRename(field)
    const english = dialog.getByRole('textbox', { name: 'English' })
    const chineseInput = dialog.getByRole('textbox', { name: '中文' })
    expect(english).toHaveFocus()
    expect(chineseInput).toBeVisible()
    await user.keyboard(name)
    if (chinese) await user.type(chineseInput, chinese)
    await user.click(dialog.getByRole('button', { name: 'dashboards.apply' }))
    const renamed = canvas.getByRole('button', { name: name.trim() })
    await waitFor(() => expect(renamed).toHaveFocus())
  }

  await rename('Region', ' Sales region ')
  await rename('amount', 'Revenue', '收入')
  const labels = { region: { EN: 'Sales region', zh: '地区', ja: '地域' }, sum_amount: { en: 'Revenue', zh: '收入' } }
  expect(mocks.chart.mock.calls.at(-1)?.[0].panel).toMatchObject({ labels, question: buildQuestion(form) })
  expect(dashboardDrafts.getPanel('', board.id, 'panel')?.form.labels).toEqual(labels)

  await user.click(screen.getByRole('tab', { name: 'dashboards.tabContent' }))
  const content = within(screen.getByRole('tabpanel', { name: 'dashboards.tabContent' }))
  expect(content.getByRole('heading', { name: 'dashboards.fieldFormats' })).toBeVisible()
  expect(content.queryByRole('button', { name: 'Sales region' })).toBeNull()
  await user.click(content.getByRole('button', { name: 'Revenue' }))
  const format = within(screen.getByRole('dialog', { name: 'Revenue' }))
  expect(format.queryByText('datasets.displayName')).toBeNull()
  expect(format.queryByRole('button', { name: 'dashboards.fieldReset' })).toBeNull()
  await user.selectOptions(format.getByRole('combobox', { name: 'dashboards.formatUnit' }), 'percent')
  expect(dashboardDrafts.getPanel('', board.id, 'panel')?.form.display.fields).toEqual({ sum_amount: { unit: 'percent' } })
  await user.click(format.getByRole('button', { name: 'dashboards.fieldReset' }))
  expect(dashboardDrafts.getPanel('', board.id, 'panel')?.form.display.fields).toBeUndefined()
  expect(dashboardDrafts.getPanel('', board.id, 'panel')?.form.labels).toEqual(labels)
  await user.keyboard('{Escape}')

  const dialog = await openRename('Revenue')
  expect(dialog.getByRole('textbox', { name: 'English' })).toHaveValue('Revenue')
  expect(dialog.getByRole('textbox', { name: '中文' })).toHaveValue('收入')
  await user.click(dialog.getByRole('button', { name: 'dashboards.restoreFieldName' }))
  expect(canvas.getByRole('button', { name: 'amount' })).toBeVisible()
  expect(mocks.chart.mock.calls.at(-1)?.[0].panel.labels).toEqual({ region: labels.region })
})

it('applies edited preview conditions after the dialog is confirmed', async () => {
  const user = userEvent.setup()
  mount()
  await screen.findByTestId('preview-result')
  const condition = await screen.findByRole('button', { name: 'region dashboards.opEq east' })
  condition.focus()
  await user.keyboard('{Enter}')
  const dialog = screen.getByRole('dialog', { name: 'dashboards.editCondition' })
  expect(within(dialog).getByRole('combobox', { name: 'dashboards.filterColumn' })).toHaveFocus()
  const value = within(dialog).getByPlaceholderText('dashboards.conditionValue')
  await user.clear(value)
  await user.type(value, 'west')
  const before = mocks.chart.mock.calls.at(-1)?.[0]
  expect(JSON.stringify(before.fixedFilters)).toContain('east')
  expect(JSON.stringify(before.fixedFilters)).not.toContain('west')
  await user.click(within(dialog).getByRole('button', { name: 'dashboards.apply' }))
  expect(condition).toHaveFocus()
  const after = mocks.chart.mock.calls.at(-1)?.[0]
  expect(JSON.stringify(after.fixedFilters)).toContain('west')
})

it('uses explicit add and remove actions for overlapping field roles', async () => {
  const user = userEvent.setup()
  mount()
  const filters = within(await screen.findByRole('group', { name: 'dashboards.fieldGroupFilters' }))
  const dimensions = within(screen.getByRole('group', { name: 'datasets.flagDimension' }))
  const aggregates = within(screen.getByRole('group', { name: 'datasets.flagAggregatable' }))

  await user.click(filters.getByRole('button', { name: 'dashboards.fieldGroupFilters' }))
  const amountFilter = await filters.findByRole('button', { name: 'dashboards.addFieldNamed amount' })
  await user.click(amountFilter)
  const condition = screen.getByRole('dialog', { name: 'dashboards.addCondition' })
  expect(within(condition).getByRole('combobox', { name: 'dashboards.filterColumn' })).toHaveValue('amount')
  await user.click(within(condition).getByRole('button', { name: 'common.cancel' }))
  expect(amountFilter).toHaveFocus()

  await user.click(aggregates.getByRole('button', { name: 'datasets.flagAggregatable' }))
  expect(aggregates.queryByRole('button', { name: 'region' })).toBeNull()
  expect(aggregates.queryByRole('button', { name: 'dashboards.addFieldNamed amount' })).toBeNull()
  await user.click(aggregates.getByRole('button', { name: 'amount' }))
  expect(screen.getByRole('dialog', { name: 'datasets.fieldProperties' })).toBeVisible()
  await user.keyboard('{Escape}')
  expect(mocks.chart.mock.calls.at(-1)?.[0].panel.question).toEqual(buildQuestion(form))

  await user.click(dimensions.getByRole('button', { name: 'datasets.flagDimension' }))
  await user.click(dimensions.getByRole('button', { name: 'amount' }))
  await user.keyboard('{Escape}')
  expect(mocks.chart.mock.calls.at(-1)?.[0].panel.question).toEqual(buildQuestion(form))
  await user.click(dimensions.getByRole('button', { name: 'dashboards.addFieldNamed amount' }))
  expect(dimensions.queryByRole('button', { name: 'dashboards.addFieldNamed amount' })).toBeNull()
  expect(dashboardDrafts.getPanel('', board.id, 'panel')?.form.rows).toEqual(['region', 'amount'])
  const canvas = within(document.getElementById('wb-explore-preview')!)
  await user.click(canvas.getByRole('button', { name: 'dashboards.removeMeasure' }))
  await user.click(aggregates.getByRole('button', { name: 'datasets.flagAggregatable' }))
  expect(aggregates.getByRole('button', { name: 'dashboards.addFieldNamed amount' })).toBeVisible()
  expect(dashboardDrafts.getPanel('', board.id, 'panel')?.form.rows).toEqual(['region', 'amount'])
})

it('keeps all five categories in order and opens only one, including during search', async () => {
  const user = userEvent.setup()
  const shape = await mocks.shape()
  mocks.shape.mockResolvedValue({ ...shape, dataset: { ...shape.dataset, columns: [
    ...shape.dataset.columns, { name: 'filter_only', type: 'text', show: false, filter: true, aggregate: false },
  ] } })
  mount()

  const fields = within(await screen.findByRole('complementary', { name: 'dashboards.mobileFields' }))
  const headings = fields.getAllByRole('heading')
  expect(headings.map((heading) => heading.textContent)).toEqual([
    'datasets.flagDimension', 'datasets.flagAggregatable', 'datasets.tabMeasures', 'dashboards.fieldGroupDefinitions', 'dashboards.fieldGroupFilters',
  ])
  const selected = () => fields.getAllByRole('button', { expanded: true }).map((button) => button.textContent)
  expect(selected()).toEqual(['datasets.flagDimension'])
  await user.click(fields.getByRole('button', { name: 'datasets.tabMeasures' }))
  expect(selected()).toEqual(['datasets.tabMeasures'])
  expect(await fields.findByText('dashboards.fieldGroupEmpty')).toBeVisible()

  const search = fields.getByRole('textbox', { name: 'datasets.content.searchFields' })
  await user.type(search, 'filter_only')
  expect(selected()).toEqual(['dashboards.fieldGroupFilters'])
  expect(fields.getByRole('button', { name: 'filter_only' })).toBeVisible()
  expect(headings).toHaveLength(5)
})

it.each([true, false])('shows a shared named condition once and saves only its panel reference (remove %s)', async (remove) => {
  const user = userEvent.setup()
  const { dataset } = await mocks.shape()
  const refs = [{ name: 'paid' }]
  mocks.shape.mockResolvedValue({ dataset: { ...dataset, defaultLocale: 'en', dataDefinitions: [
    { name: 'net', kind: 'metric', labels: { en: 'Received' }, requires: { mode: 'all', conditions: ['paid'] } },
    { name: 'paid', kind: 'filter', labels: { en: 'Paid orders' } },
  ] } })
  const source = { ...form, measures: ['definition:net'], definitionFilters: refs }
  const section = { id: 'sales', dataset: 'orders', title: 'Sales', definitionFilters: refs }
  const panel = { ...board.body.panels[0], dataset: undefined, section: section.id, question: buildQuestion(source), viz: figure(source) }
  mocks.dashboard.mockResolvedValue({ dashboard: { ...board, body: { ...board.body, sections: [section], panels: [panel] } } })
  mount()
  const filters = within(await screen.findByRole('group', { name: 'dashboards.conditions' }))
  expect(await filters.findByRole('button', { name: 'Paid orders' })).toBeVisible()
  expect(filters.getAllByText(/Paid orders/)).toHaveLength(1)
  expect(filters.getByText('dashboards.conditionBoth')).toBeVisible()
  const clear = filters.getByRole('button', { name: 'dashboards.removeLocalCondition' })
  expect(clear).toHaveAttribute('title', 'dashboards.removeLocalCondition')
  if (remove) {
    await user.click(clear)
    expect(filters.getByText('dashboards.groupCondition')).toBeVisible()
    expect(filters.queryByRole('button', { name: 'dashboards.removeLocalCondition' })).toBeNull()
    expect(screen.queryByRole('status', { name: 'datasets.requiredConditions' })).toBeNull()
  }
  expect(mocks.chart.mock.calls.at(-1)?.[0].panel.question.definitionFilters).toEqual(refs)
  await user.click(screen.getByRole('button', { name: 'dashboards.savePanel' }))
  await screen.findByRole('heading', { name: 'Dashboard draft' })
  const saved = dashboardDrafts.get('', board.id)?.body
  expect(saved?.panels[0].question?.definitionFilters).toEqual(remove ? undefined : refs)
  expect(saved?.sections?.[0].definitionFilters).toEqual(refs)
})

it('finds and adds data definitions by display name and previews their structured references', async () => {
  const user = userEvent.setup()
  const { dataset } = await mocks.shape()
  mocks.shape.mockResolvedValue({ dataset: { ...dataset, defaultLocale: 'zh', dataDefinitions: [
    { name: 'net_revenue', kind: 'metric', labels: { zh: '净收入' }, description: '', expression: 'SUM(amount)',
      requires: { mode: 'all', conditions: ['east_orders'] } },
    { name: 'east_orders', kind: 'filter', labels: { zh: '华东订单' }, description: '', expression: "region = 'east'" },
  ] } })
  mount()

  const search = await screen.findByRole('textbox', { name: 'datasets.content.searchFields' })
  await user.type(search, '净收入')
  const definitions = () => within(screen.getByRole('group', { name: 'dashboards.fieldGroupDefinitions' }))
  expect(definitions().getByRole('button', { name: '净收入' })).toBeVisible()
  await user.click(definitions().getByRole('button', { name: 'dashboards.addFieldNamed 净收入' }))
  expect(screen.getByRole('button', { name: 'dashboards.savePanel' })).toBeDisabled()
  expect(screen.getByRole('status', { name: 'datasets.requiredConditions' })).toHaveTextContent('华东订单')
  expect(screen.queryByTestId('preview-result')).toBeNull()
  await user.clear(search)
  await user.type(search, '华东订单')
  const conditions = within(screen.getByRole('group', { name: 'dashboards.fieldGroupFilters' }))
  await user.click(conditions.getByRole('button', { name: 'dashboards.addFieldNamed 华东订单' }))
  expect(within(screen.getByRole('group', { name: 'dashboards.conditions' })).getByRole('button', { name: '华东订单' })).toBeVisible()
  expect(screen.queryByText(/@net_revenue|@east_orders/)).toBeNull()
  expect(screen.getByRole('button', { name: 'dashboards.savePanel' })).toBeEnabled()
  expect(screen.queryByRole('status', { name: 'datasets.requiredConditions' })).toBeNull()
  expect(mocks.chart.mock.calls.at(-1)?.[0].panel.question).toMatchObject({
    select: [...buildQuestion(form).select, { key: 'definition_net_revenue', expr: { kind: 'definition', name: 'net_revenue' } }],
    definitionFilters: [{ name: 'east_orders' }],
  })
})

it('finds a nested field under its declared role and opens the parent for inspection', async () => {
  const user = userEvent.setup()
  const container = { show: false, filter: false, aggregate: false, time: false }
  mocks.shape.mockResolvedValue({ dataset: { slug: 'orders', name: 'Orders', defaultLocale: 'en', measures: [], columns: [
    { ...container, name: 'packages', type: 'array', element: {
      ...container, name: 'element', type: 'struct', fields: [
        { ...container, name: 'quantity', type: 'number', aggregate: true },
      ],
    } },
  ] } })
  mount()
  await user.type(await screen.findByRole('textbox', { name: 'datasets.content.searchFields' }), 'quantity')
  const group = within(await screen.findByRole('group', { name: 'datasets.flagAggregatable' }))
  const field = group.getByRole('button', { name: 'packages' })
  expect(group.getByRole('button', { name: 'datasets.toggleFieldChildren' })).toHaveAttribute('aria-expanded', 'true')
  await user.click(field)
  const drawer = within(await screen.findByRole('dialog', { name: 'datasets.fieldProperties' }))
  await user.click(drawer.getByRole('button', { name: 'quantity' }))
  expect(drawer.getByText('datasets.schemaPath').nextElementSibling).toHaveTextContent('packages[].quantity')
  expect(mocks.chart.mock.calls.at(-1)?.[0].panel.question).toEqual(buildQuestion(form))
})

it.each([true, false])('uses declared array types for expansion whether SQL features are advertised: %s', async (hasUnnestFeature) => {
  const user = userEvent.setup()
  const disabled = { show: false, filter: false, aggregate: false, time: false }
  const element = { ...disabled, name: '', type: 'number' }
  const { dataset } = await mocks.shape()
  mocks.shape.mockResolvedValue({ sqlFeatures: hasUnnestFeature ? [{ name: 'UNNEST' }] : undefined, dataset: { ...dataset, columns: [
    ...dataset.columns,
    { ...element, name: 'hidden_scalar' },
    { ...disabled, name: 'hidden_array', type: 'array', element },
    { ...disabled, name: 'shown_array', type: 'array', element: { ...element, show: true } },
    { ...disabled, name: 'aggregate_array', type: 'array', element: { ...element, aggregate: true } },
  ] } })
  mount()

  const dimensions = within(await screen.findByRole('group', { name: 'datasets.flagDimension' }))
  expect(await dimensions.findByText('shown_array')).toBeVisible()
  expect(dimensions.queryByText('aggregate_array')).toBeNull()
  expect(dimensions.queryByText('hidden_array')).toBeNull()
  const aggregates = within(screen.getByRole('group', { name: 'datasets.flagAggregatable' }))
  await user.click(aggregates.getByRole('button', { name: 'datasets.flagAggregatable' }))
  expect(aggregates.getByText('aggregate_array')).toBeVisible()
  expect(aggregates.queryByText('hidden_scalar')).toBeNull()
  expect(aggregates.queryByText('hidden_array')).toBeNull()
  expect(aggregates.queryByText('shown_array')).toBeNull()

  expect(aggregates.getByRole('button', { name: 'dashboards.arrayAnalyzeFor aggregate_array' })).toBeVisible()
  const grain = within(screen.getByRole('group', { name: 'dashboards.arrayGrain' }))
  await user.click(grain.getByRole('button', { name: 'dashboards.arrayChoose' }))
  const options = within(screen.getByRole('menu'))
  expect(options.getAllByRole('menuitem').map(option => option.textContent)).toEqual(['hidden_array', 'shown_array', 'aggregate_array'])
  await user.click(options.getByRole('menuitem', { name: 'hidden_array' }))
  await user.click(screen.getByRole('button', { name: 'dashboards.arrayWarningContinue' }))
  expect(grain.getByRole('button', { name: 'dashboards.arrayStopFor hidden_array' })).toBeVisible()
  expect(aggregates.queryByText('hidden_array')).toBeNull()
  await user.click(aggregates.getByRole('button', { name: 'dashboards.addFieldNamed dashboards.elementCount' }))
  expect(mocks.chart.mock.calls.at(-1)?.[0].panel.question).toMatchObject({
    expandArrays: ['hidden_array'],
    select: [{ expr: { kind: 'column', name: 'region' } }, { expr: { kind: 'call', fn: 'count', args: [] } }],
  })
})

it('can count expanded rows from a declared array without an element schema', async () => {
  const user = userEvent.setup()
  const { dataset } = await mocks.shape()
  mocks.shape.mockResolvedValue({ dataset: { ...dataset, columns: [
    ...dataset.columns, { name: 'legacy_array', type: 'array', show: false, filter: false, aggregate: false, time: false },
  ] } })
  mount()
  const grain = within(await screen.findByRole('group', { name: 'dashboards.arrayGrain' }))
  await user.click(grain.getByRole('button', { name: 'dashboards.arrayChoose' }))
  await user.click(screen.getByRole('menuitem', { name: 'legacy_array' }))
  await user.click(screen.getByRole('button', { name: 'dashboards.arrayWarningContinue' }))
  const aggregates = within(screen.getByRole('group', { name: 'datasets.flagAggregatable' }))
  await user.click(aggregates.getByRole('button', { name: 'datasets.flagAggregatable' }))
  expect(aggregates.queryByText('legacy_array')).toBeNull()
  await user.click(aggregates.getByRole('button', { name: 'dashboards.addFieldNamed dashboards.elementCount' }))
  expect(mocks.chart.mock.calls.at(-1)?.[0].panel.question).toMatchObject({
    expandArrays: ['legacy_array'],
    select: [{ expr: { kind: 'column', name: 'region' } }, { expr: { kind: 'call', fn: 'count', args: [] } }],
  })
})

it('does not offer field counts for a dimension without aggregation permission', async () => {
  const user = userEvent.setup()
  const [panel] = board.body.panels
  const question = buildQuestion({ ...form, measures: [`${DISTINCT_COUNT}:region`, 'sum:amount'] })
  mocks.dashboard.mockResolvedValue({ dashboard: { ...board, body: { ...board.body, panels: [{ ...panel, question }] } } })
  mount()

  const dimensions = within(await screen.findByRole('group', { name: 'datasets.flagDimension' }))
  const region = await dimensions.findByRole('button', { name: 'region' })
  const canvas = within(document.getElementById('wb-explore-preview')!)
  const measureSlot = canvas.getByText('dashboards.measure', { exact: true }).parentElement!
  const selected = within(measureSlot)
  fireEvent.dragStart(region)
  expect(measureSlot).not.toHaveAttribute('data-drop')
  fireEvent.drop(measureSlot)
  expect(mocks.chart.mock.calls.at(-1)?.[0].panel.question).toEqual(question)

  await user.click(selected.getByRole('button', { name: 'region' }))
  const menu = within(screen.getByRole('menu'))
  expect(menu.queryByText('dashboards.aggregateCount', { exact: true })).toBeNull()
  expect(menu.queryByText('dashboards.aggregateCountDistinct', { exact: true })).toBeNull()
  await user.keyboard('{Escape}')
  await user.click(selected.getByRole('button', { name: 'amount' }))
  expect(within(screen.getByRole('menu')).getByText('dashboards.aggregateCount', { exact: true })).toBeVisible()
  await user.keyboard('{Escape}')

  fireEvent.dragStart(dimensions.getByRole('button', { name: 'amount' }))
  expect(measureSlot).toHaveAttribute('data-drop')
  fireEvent.drop(measureSlot)
  expect(mocks.chart.mock.calls.at(-1)?.[0].panel.question).toEqual(question)
  expect(screen.queryByRole('option', { name: 'dashboards.aggregateSum' })).toBeNull()
  await user.click(screen.getByRole('option', { name: 'dashboards.aggregateCount' }))
  expect(mocks.chart.mock.calls.at(-1)?.[0].panel.question.select.at(-1).expr).toEqual({
    kind: 'call', fn: 'count', args: [{ kind: 'column', name: 'amount' }],
  })
})

it('warns about parallel array expansions and remembers the choice only when confirmed', async () => {
  const user = userEvent.setup()
  const container = { type: 'array', show: false, filter: true, aggregate: false, time: false, element: {
    name: '', type: 'text', show: true, filter: true, aggregate: false, time: false,
  } }
  const shape = (await mocks.shape()).dataset
  mocks.shape.mockResolvedValue({ sqlFunctions: [{ name: 'array_contains' }],
    dataset: { ...shape, columns: [...shape.columns, ...['tags', 'channels', 'regions'].map((name) => ({ ...container, name }))] } })
  mount()
  const dimensions = within(await screen.findByRole('group', { name: 'datasets.flagDimension' }))
  const warnings = () => within(screen.getByRole('dialog', { name: 'dashboards.arrayWarningTitle' }))
  const expand = async (path: string) => user.click(await dimensions.findByRole('button', { name: `dashboards.arrayAnalyzeFor ${path}` }))
  await expand('tags')
  expect(warnings().getByText('dashboards.arrayWarningRemove')).toBeVisible()
  expect(warnings().queryByRole('checkbox')).toBeNull()
  await user.click(warnings().getByRole('button', { name: 'dashboards.arrayWarningContinue' }))
  await expand('channels')
  await user.click(warnings().getByRole('checkbox'))
  await user.click(warnings().getByRole('button', { name: 'common.cancel' }))
  expect(dashboardDrafts.getPanel('', board.id, 'panel')?.form.expandArrays).toEqual(['tags'])
  await expand('channels')
  expect(warnings().getByRole('checkbox')).not.toBeChecked()
  await user.click(warnings().getByRole('checkbox'))
  await user.click(warnings().getByRole('button', { name: 'dashboards.arrayWarningContinue' }))
  await expand('regions')
  expect(screen.queryByRole('dialog')).toBeNull()
  expect(dashboardDrafts.getPanel('', board.id, 'panel')?.form.expandArrays).toEqual(['tags', 'channels', 'regions'])
  expect(localStorage.getItem('wb.dashboard.skip-multiple-array-warning')).toBe('1')
})

it('adds an authorized map value for a known key without requesting the list of keys', async () => {
  const user = userEvent.setup()
  const container = { show: false, filter: false, aggregate: false, time: false }
  mocks.shape.mockResolvedValue({ dataset: { slug: 'orders', name: 'Orders', defaultLocale: 'en', mapLookup: true, measures: [], columns: [
    { ...container, name: 'region', type: 'text', show: true, filter: true },
    { ...container, name: 'shipping', type: 'map', key: { ...container, name: '', type: 'text' }, value: {
      ...container, name: '', type: 'struct', fields: [
        { ...container, name: 'quantity', type: 'number', aggregate: true },
        { ...container, name: 'carrier', type: 'text', filter: true },
      ],
    } },
  ] } })
  mount()
  await user.type(await screen.findByRole('textbox', { name: 'datasets.content.searchFields' }), 'quantity')
  const aggregates = within(await screen.findByRole('group', { name: 'datasets.flagAggregatable' }))
  await user.click(aggregates.getByRole('button', { name: 'dashboards.mapAddKeysFor' }))
  const dialog = within(await screen.findByRole('dialog', { name: 'dashboards.mapLookup' }))
  await user.type(dialog.getByRole('textbox'), 'express')
  await user.click(dialog.getByRole('button', { name: 'dashboards.add' }))
  await user.click(dialog.getByRole('button', { name: 'dashboards.mapShowKeys' }))
  expect(mocks.keys).not.toHaveBeenCalled()
  expect(aggregates.queryByRole('button', { name: 'carrier' })).toBeNull()
  await user.click(aggregates.getByRole('button', { name: 'dashboards.addFieldNamed quantity' }))
  expect(within(screen.getByRole('listbox')).queryByRole('option', { selected: true })).toBeNull()
  await user.click(screen.getByRole('option', { name: 'dashboards.aggregateSum' }))
  expect(mocks.chart.mock.calls.at(-1)?.[0].panel.question.select.at(-1).expr).toEqual({
    kind: 'call', fn: 'sum', args: [{ kind: 'field', field: 'quantity', args: [{ kind: 'index', args: [
      { kind: 'column', name: 'shipping' }, { kind: 'literal', type: 'text', value: 'express' },
    ] }] }],
  })
})

it('opens the same Map icon before and after adding several shared keys', async () => {
  const user = userEvent.setup()
  const field = { show: false, filter: false, aggregate: false, time: false }
  mocks.shape.mockResolvedValue({ dataset: { slug: 'orders', name: 'Orders', defaultLocale: 'en', mapLookup: true, measures: [], columns: [
    { ...field, name: 'shipping', type: 'map', keys: true, key: { ...field, name: '', type: 'text' }, value: {
      ...field, name: '', type: 'number', show: true, filter: true, aggregate: true,
    } },
  ] } })
  mocks.keys.mockResolvedValue({ items: ['express', 'standard'] })
  mount()
  const dimensions = within(await screen.findByRole('group', { name: 'datasets.flagDimension' }))
  const aggregate = within(screen.getByRole('group', { name: 'datasets.flagAggregatable' }))
  const trigger = await dimensions.findByRole('button', { name: 'dashboards.mapAddKeysFor' })
  expect(dimensions.getByRole('button', { name: 'shipping' })).toHaveAttribute('aria-haspopup', 'dialog')
  expect(dimensions.queryByRole('button', { name: 'datasets.toggleFieldChildren' })).toBeNull()
  await user.click(trigger)
  const dialog = within(await screen.findByRole('dialog', { name: 'dashboards.mapLookup' }))
  await user.click(await dialog.findByRole('checkbox', { name: 'express' }))
  const key = dialog.getByRole('textbox')
  await user.type(key, 'stand')
  expect(dialog.queryByRole('checkbox', { name: 'express' })).toBeNull()
  await user.click(dialog.getByRole('checkbox', { name: 'standard' }))
  await user.click(dialog.getByRole('button', { name: 'dashboards.mapShowKeys' }))
  expect(dimensions.getByRole('button', { name: '["express"]' })).toBeVisible()
  expect(dimensions.getByRole('button', { name: '["standard"]' })).toBeVisible()
  expect(dimensions.getByRole('button', { name: 'dashboards.mapAddKeysFor' })).toBe(trigger)
  expect(trigger).toHaveFocus()
  await user.click(aggregate.getByRole('button', { name: 'datasets.flagAggregatable' }))
  await user.click(aggregate.getByRole('button', { name: 'datasets.toggleFieldChildren' }))
  expect(aggregate.getByRole('button', { name: '["standard"]' })).toBeVisible()
  await user.click(dimensions.getByRole('button', { name: 'datasets.flagDimension' }))
  const reopenedTrigger = dimensions.getByRole('button', { name: 'dashboards.mapAddKeysFor' })
  await user.click(reopenedTrigger)
  const reopened = within(await screen.findByRole('dialog', { name: 'dashboards.mapLookup' }))
  expect(await reopened.findByRole('checkbox', { name: 'express' })).toBeDisabled()
  await user.keyboard('{Escape}')
  expect(screen.queryByRole('dialog', { name: 'dashboards.mapLookup' })).toBeNull()
  expect(reopenedTrigger).toHaveFocus()
  expect(mocks.keys).toHaveBeenCalledTimes(1)
})

it('applies a panel to its section and keeps the dashboard draft version', async () => {
  const user = userEvent.setup()
  const section = { id: 'sales', title: 'Sales', dataset: 'orders', filters: [
    { id: 'abcd', kind: 'enum' as const, slot: { field: 'region' }, default: ['west'] },
  ] }
  dashboardDrafts.set('', board.id, {
    name: 'Draft board', description: '',
    body: { ...board.body, sections: [section], panels: [{ ...board.body.panels[0], dataset: undefined, section: section.id }] },
    baseVersion: 2,
  })
  mount()
  await waitFor(() => expect(mocks.chart.mock.calls.at(-1)?.[0]).toMatchObject({
    fixedFilters: form.filters,
    filters: [{ field: 'region', op: 'in', values: ['west'] }],
  }))
  const filter = screen.getByRole('button', { name: 'region dashboards.opEq east' })
  await user.click(filter)
  const dialog = screen.getByRole('dialog', { name: 'dashboards.editCondition' })
  await user.clear(within(dialog).getByPlaceholderText('dashboards.conditionValue'))
  await user.type(within(dialog).getByPlaceholderText('dashboards.conditionValue'), 'canceled')
  await user.click(within(dialog).getByRole('button', { name: 'common.cancel' }))
  const discard = within(screen.getByRole('dialog', { name: 'common.discardChangesTitle' }))
  await user.click(discard.getByRole('button', { name: 'common.discard' }))
  expect(filter).toHaveTextContent('east')
  const tabs = await screen.findByRole('tablist', { name: 'dashboards.mobileConfig' })
  await user.click(within(tabs).getByRole('tab', { name: 'dashboards.tabContent' }))
  const title = panelTitle()
  await user.clear(title)
  await user.type(title, 'Updated totals')
  await user.click(screen.getByRole('button', { name: 'dashboards.savePanel' }))

  await screen.findByRole('heading', { name: 'Dashboard draft' })
  expect(dashboardDrafts.getPanel('', board.id, 'panel')).toBeNull()
  expect(dashboardDrafts.get('', board.id)).toMatchObject({
    name: 'Draft board', baseVersion: 2,
    body: { sections: [section], panels: [{ id: 'panel', section: section.id,
      title: { en: 'Updated totals', zh: form.title }, filters: form.filters }] },
  })
})

it('supports arrows and Home/End for tabs in a 820px container and keeps hidden panels out of interaction', async () => {
  mocks.width = 820
  const user = userEvent.setup()
  mount()
  const tabs = await screen.findByRole('tablist', { name: 'dashboards.exploreEdit' })
  const preview = within(tabs).getByRole('tab', { name: 'dashboards.mobilePreview' })
  await user.click(preview)
  await user.keyboard('{Home}')
  expect(within(tabs).getByRole('tab', { name: 'dashboards.mobileFields' }).getAttribute('aria-selected')).toBe('true')
  expect(document.getElementById('wb-explore-preview')?.hidden).toBe(true)
  expect(document.getElementById('wb-explore-preview')?.hasAttribute('inert')).toBe(true)
  expect(document.getElementById('wb-explore-fields')?.hidden).toBe(false)
  await user.keyboard('{End}')
  expect(within(tabs).getByRole('tab', { name: 'dashboards.mobileConfig' }).getAttribute('aria-selected')).toBe('true')
  expect(document.getElementById('wb-explore-fields')?.hidden).toBe(true)
  expect(document.getElementById('wb-explore-config')?.hidden).toBe(false)
  expect(screen.getByRole('tablist', { name: 'dashboards.mobileConfig' })).toBeTruthy()
})

it('resizes both side panels and restores their visibility, widths and title draft after canvas focus', async () => {
  const user = userEvent.setup()
  mount()
  const tabs = await screen.findByRole('tablist', { name: 'dashboards.mobileConfig' })
  await user.click(within(tabs).getByRole('tab', { name: 'dashboards.tabContent' }))
  const title = panelTitle()
  await user.clear(title)
  await user.type(title, 'Canvas draft')
  const fields = screen.getByRole('separator', { name: 'dashboards.mobileFields' })
  const config = screen.getByRole('separator', { name: 'dashboards.mobileConfig' })
  fireEvent.keyDown(fields, { key: 'ArrowRight' })
  fireEvent.keyDown(config, { key: 'ArrowLeft' })
  expect(fields).toHaveAttribute('aria-valuenow', '236')
  expect(config).toHaveAttribute('aria-valuenow', '296')
  fireEvent.pointerDown(fields, { button: 0, clientX: 100 })
  fireEvent.pointerMove(window, { clientX: 140 })
  fireEvent.pointerUp(window)
  fireEvent.pointerDown(config, { button: 0, clientX: 300 })
  fireEvent.pointerMove(window, { clientX: 260 })
  fireEvent.pointerUp(window)
  expect(fields).toHaveAttribute('aria-valuenow', '276')
  expect(config).toHaveAttribute('aria-valuenow', '336')
  expect(fields).toHaveAttribute('aria-valuemax', '520')
  fireEvent.keyDown(fields, { key: 'End' })
  expect(localStorage.getItem('wb.pane.width:explore.fields')).toBe('520')
  fireEvent.doubleClick(fields)
  expect(fields).toHaveAttribute('aria-valuenow', '220')
  fireEvent.pointerDown(fields, { button: 0, clientX: 100 })
  fireEvent.pointerMove(window, { clientX: 156 })
  fireEvent.pointerUp(window)
  const preview = screen.getByTestId('preview-result')
  await user.click(screen.getByRole('button', { name: 'dashboards.mobileFields' }))
  expect(document.getElementById('wb-explore-fields')).toHaveAttribute('hidden')
  expect(document.getElementById('wb-explore-fields')).toHaveAttribute('inert')
  await user.click(screen.getByRole('button', { name: 'dashboards.focusCanvas' }))
  expect(screen.getByRole('button', { name: 'dashboards.exitFocusCanvas' })).toHaveAttribute('aria-pressed', 'true')
  expect(screen.queryByRole('separator')).toBeNull()
  expect(document.getElementById('wb-explore-config')).toHaveAttribute('inert')
  expect(screen.getByTestId('preview-result')).toBe(preview)
  expect(localStorage.getItem('wb.pane.explore.fields')).toBe('0')
  expect(localStorage.getItem('wb.pane.explore.config')).toBe('1')
  await user.click(screen.getByRole('button', { name: 'dashboards.exitFocusCanvas' }))
  expect(screen.getByRole('button', { name: 'dashboards.mobileFields' })).toHaveAttribute('aria-expanded', 'false')
  expect(screen.getByRole('button', { name: 'dashboards.mobileConfig' })).toHaveAttribute('aria-expanded', 'true')
  expect(panelTitle()).toBe(title)
  expect(title).toHaveValue('Canvas draft')
  expect(dashboardDrafts.getPanel('', board.id, 'panel')?.form.title).toEqual({ en: 'Canvas draft', zh: form.title })
  await user.click(screen.getByRole('button', { name: 'dashboards.mobileFields' }))
  expect(screen.getByRole('separator', { name: 'dashboards.mobileFields' })).toHaveAttribute('aria-valuenow', '276')
  expect(screen.getByRole('separator', { name: 'dashboards.mobileConfig' })).toHaveAttribute('aria-valuenow', '336')
  fireEvent.doubleClick(screen.getByRole('separator', { name: 'dashboards.mobileConfig' }))
  expect(screen.getByRole('separator', { name: 'dashboards.mobileConfig' })).toHaveAttribute('aria-valuenow', '280')
})

it('keeps the preview and configuration draft mounted across narrow tabs, focus and container expansion', async () => {
  mocks.width = 820
  const user = userEvent.setup()
  mount()
  const tabs = await screen.findByRole('tablist', { name: 'dashboards.exploreEdit' })
  const preview = screen.getByTestId('preview-result')
  await user.click(within(tabs).getByRole('tab', { name: 'dashboards.mobileConfig' }))
  await user.click(within(screen.getByRole('tablist', { name: 'dashboards.mobileConfig' })).getByRole('tab', { name: 'dashboards.tabContent' }))
  const title = panelTitle()
  await user.clear(title)
  await user.type(title, 'Narrow draft')
  await user.click(screen.getByRole('button', { name: 'dashboards.focusCanvas' }))
  expect(screen.queryByRole('tablist', { name: 'dashboards.exploreEdit' })).toBeNull()
  expect(screen.getByTestId('preview-result')).toBe(preview)
  await user.click(screen.getByRole('button', { name: 'dashboards.exitFocusCanvas' }))
  expect(screen.getByRole('tab', { name: 'dashboards.mobileConfig' })).toHaveAttribute('aria-selected', 'true')
  expect(panelTitle()).toBe(title)
  expect(title).toHaveValue('Narrow draft')
  await user.click(screen.getByRole('tab', { name: 'dashboards.mobileFields' }))
  expect(title.closest('#wb-explore-config')).toHaveAttribute('inert')
  act(() => { mocks.observers.forEach((callback) => callback([{ contentRect: { width: 1440 } }])) })
  expect(screen.queryByRole('tablist', { name: 'dashboards.exploreEdit' })).toBeNull()
  expect(screen.getAllByRole('separator')).toHaveLength(2)
  expect(panelTitle()).toBe(title)
  expect(screen.getByTestId('preview-result')).toBe(preview)
})

it('reserves at least 420px for the canvas and restores constrained widths after focus', async () => {
  mocks.width = 1100
  localStorage.setItem('wb.pane.width:explore.fields', '340')
  localStorage.setItem('wb.pane.width:explore.config', '400')
  const user = userEvent.setup()
  mount()
  await screen.findByTestId('preview-result')
  const widths = () => screen.getAllByRole('separator').map((handle) => Number(handle.getAttribute('aria-valuenow')))
  const before = widths()
  expect(before[0] + before[1] + 16 + 420).toBeLessThanOrEqual(1100)
  await user.click(screen.getByRole('button', { name: 'dashboards.focusCanvas' }))
  await user.click(screen.getByRole('button', { name: 'dashboards.exitFocusCanvas' }))
  expect(widths()).toEqual(before)
  expect(localStorage.getItem('wb.pane.width:explore.fields')).toBe('340')
  expect(localStorage.getItem('wb.pane.width:explore.config')).toBe('400')
})

it.each(['cancel', 'Escape'])('returns to the dashboard when the first dataset picker exits by %s', async (exit) => {
  const user = userEvent.setup()
  mount(false)
  const dialog = await screen.findByRole('dialog')
  if (exit === 'cancel') await user.click(within(dialog).getByRole('button', { name: 'common.cancel' }))
  else await user.keyboard('{Escape}')
  expect(await screen.findByRole('heading', { name: 'Dashboard draft' })).toBeVisible()
  expect(screen.queryByRole('dialog')).toBeNull()
})

it('shows available dataset sources directly without exposing datasets lacking query permission', async () => {
  const user = userEvent.setup()
  mount(false)
  const dialog = await screen.findByRole('dialog')
  expect(within(dialog).getAllByRole('heading')).toHaveLength(1)
  await user.click(await within(dialog).findByRole('combobox', { name: 'dashboards.dataset' }))
  expect(await screen.findByRole('option', { name: 'Orders' })).toBeTruthy()
  expect(screen.queryByRole('option', { name: 'Denied' })).toBeNull()
  await user.click(screen.getByRole('option', { name: 'Orders' }))
  await user.click(within(dialog).getByRole('button', { name: 'dashboards.apply' }))
  expect(screen.queryByRole('dialog')).toBeNull()
  expect(mocks.datasets).toHaveBeenCalledWith({ home: '', pageSize: 100 })
  await waitFor(() => expect(mocks.shape).toHaveBeenCalledWith('orders', { group: '', expressions: true }))
})
