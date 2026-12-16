import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { DataSource, Dataset, DatasetColumn } from '../../../types'
import { ContentLanguageProvider } from '@console/state/contentLanguage'
import { DatasetEditor } from './DatasetEditor'
import { TableGrid } from './TableGrid'
import { DatasetImportSection, datasetFileOf, parse } from '../transfer/DatasetPort'

const mocks = vi.hoisted(() => ({
  t: (key: string) => key,
  push: vi.fn(),
  api: {
    dataset: vi.fn(),
    listGroups: vi.fn(),
    listUsers: vi.fn(),
    datasetGrants: vi.fn(),
    dataSourceCatalogs: vi.fn(),
    dataSourceSchemas: vi.fn(),
    dataSourceTables: vi.fn(),
    previewDataset: vi.fn(),
    createDataset: vi.fn(),
    updateDataset: vi.fn(),
    setDatasetGrants: vi.fn(),
    suggestDatasetColumns: vi.fn(),
  },
}))

vi.mock('../../../i18n', () => ({
  useI18n: () => ({ t: mocks.t, locale: 'en', errorText: (error: Error) => error.message, fieldText: () => ({}) }),
}))
vi.mock('../../../lib/api', () => ({ adminApi: mocks.api, ApiError: class extends Error { fields = {} } }))
vi.mock('../../../lib/analytics', () => ({ press: vi.fn() }))
vi.mock('@console/components/editor/CodeField', () => ({
  CodeField: ({ id, label, value, readOnly, invalid, descriptionId, onChange }: {
    id?: string; label: string; value: string; readOnly?: boolean; invalid?: boolean; descriptionId?: string; onChange: (value: string) => void
  }) => <textarea id={id} aria-label={label} aria-invalid={invalid || undefined} aria-describedby={descriptionId} value={value}
    readOnly={readOnly} onChange={(event) => onChange(event.target.value)} />,
}))
vi.mock('../../../state/auth', () => ({ useAuth: () => ({ can: () => true, user: { id: 'editor' } }) }))
vi.mock('../../../state/toast', () => ({ useToast: () => ({ push: mocks.push }) }))
vi.mock('../../../lib/monaco', () => ({}))
vi.mock('@monaco-editor/react', () => ({
  default: ({ value, onChange, options }: {
    value: string; onChange: (value: string) => void; options: { readOnly?: boolean }
  }) => <textarea aria-label="JSON editor" value={value} readOnly={options.readOnly}
    onChange={(event) => onChange(event.target.value)} />,
}))

const column: DatasetColumn = {
  name: 'amount', dataType: 'number', nativeType: 'number', expression: '', temporal: false,
  filterable: true, dimension: true, aggregatable: true, format: {}, description: {}, position: 0,
}
const dataset = {
  id: 'dataset-id', name: 'Original', slug: 'dataset-test', dataSourceId: '', dataSourceName: '',
  kind: 'table', rows: [[5]], columns: [column], columnCount: 1,
  measures: [{ name: 'revenue', expression: 'SUM(amount)', description: {}, position: 0 }],
  defaultLocale: 'en', description: '', statement: '', schema: '', table: '', enabled: true,
  restricted: false, version: 3,
} as Dataset

beforeEach(() => {
  vi.resetAllMocks()
  mocks.api.dataset.mockResolvedValue({ dataset })
  mocks.api.listGroups.mockImplementation(async ({ page = 1 }) => ({ items: [], total: 0, page, pageSize: 100 }))
  mocks.api.listUsers.mockImplementation(async ({ page = 1 }) => ({ items: [], total: 0, page, pageSize: 100 }))
  mocks.api.datasetGrants.mockResolvedValue({ grants: [] })
  mocks.api.updateDataset.mockImplementation(async (_id, payload) => ({ dataset: { ...dataset, ...payload, version: 4 } }))
  mocks.api.createDataset.mockImplementation(async (payload) => ({ dataset: { ...dataset, ...payload, version: 1 } }))
  mocks.api.setDatasetGrants.mockResolvedValue({ grants: [] })
})

function mount(props: Partial<Parameters<typeof DatasetEditor>[0]> = {}, load?: () => Promise<{ locale: string; version: number }>) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } })
  const onClose = vi.fn()
  const onSaved = vi.fn()
  const options = { open: true, dataset, sources: [], onClose, onSaved, onDelete: vi.fn(), ...props }
  const wrapped = (changes?: Partial<Parameters<typeof DatasetEditor>[0]>) => {
    const editor = <DatasetEditor {...options} {...changes} />
    return <QueryClientProvider client={client}>
      {load ? <ContentLanguageProvider load={load}>{editor}</ContentLanguageProvider> : editor}
    </QueryClientProvider>
  }
  const view = render(wrapped())
  return {
    ...view, client, onClose, onSaved,
    rerenderEditor: (changes: Partial<Parameters<typeof DatasetEditor>[0]>) => view.rerender(wrapped(changes)),
  }
}

describe('dataset editing permissions and saving', () => {
  it('shows arrays, maps and structs in the preview without flattening, stringifying twice or losing empty values', async () => {
    const user = userEvent.setup()
    const source = { id: 'warehouse', slug: 'warehouse', name: 'Warehouse', engine: 'clickhouse' } as DataSource
    const fixture = { ...dataset, kind: 'physical' as const, dataSourceId: source.id, schema: 'sales', table: 'orders' }
    mocks.api.dataset.mockResolvedValue({ dataset: fixture })
    mocks.api.dataSourceSchemas.mockResolvedValue({ items: [{ name: 'sales' }] })
    mocks.api.dataSourceTables.mockResolvedValue({ items: [{ schema: 'sales', name: 'orders' }] })
    mocks.api.previewDataset.mockResolvedValue({
      columns: ['tags', 'scores', 'customer', 'items'],
      rows: [
        [['new, guest', 'store'], { service: 92 }, { city: '上海' }, [{ sku: 'A-18', quantity: 2 }]],
        [[], {}, null, '[{"price":36.50}]'],
      ],
      rowCount: 2, elapsedMs: 1, truncated: false,
    })
    mount({ dataset: fixture, sources: [source] })
    const preview = await screen.findByRole('button', { name: 'datasets.previewRun' })
    await waitFor(() => expect(preview).toBeEnabled())
    await user.click(preview)
    const dialog = within(await screen.findByRole('dialog', { name: 'datasets.previewTitle' }))
    expect(dialog.getAllByRole('cell').map(cell => cell.textContent)).toEqual([
      '["new, guest","store"]', '{"service":92}', '{"city":"上海"}', '[{"sku":"A-18","quantity":2}]',
      '[]', '{}', '—', '[{"price":36.50}]',
    ])
  })

  it('loads physical source choices and replaces columns from the previous table', async () => {
    const user = userEvent.setup()
    const source = { id: 'lake', slug: 'lake', name: 'Lake', engine: 'starrocks' } as DataSource
    mocks.api.dataSourceCatalogs.mockResolvedValue({ items: ['default_catalog', 'iceberg'] })
    mocks.api.dataSourceSchemas.mockImplementation(async (_source, catalog) => ({
      items: [{ name: catalog === 'iceberg' ? 'external' : 'internal' }],
    }))
    mocks.api.dataSourceTables.mockImplementation(async (_source, { schema }) => ({
      items: [{ name: `${schema}_table`, schema }],
    }))
    mocks.api.suggestDatasetColumns.mockImplementation(async ({ schema }) => ({
      columns: [{ ...column, name: `${schema}_column` }],
    }))
    mount({ dataset: null, sources: [source] })
    await screen.findByRole('option', { name: 'default_catalog' })
    await user.selectOptions(screen.getByLabelText('datasource.catalog'), 'default_catalog')
    await screen.findByRole('option', { name: 'internal' })
    await user.selectOptions(screen.getByLabelText('datasets.schema'), 'internal')
    const table = screen.getByRole('combobox', { name: 'datasets.table' })
    await waitFor(() => expect(table).toBeEnabled())
    await user.click(table)
    await user.click(screen.getByRole('option', { name: 'internal_table' }))
    await user.click(screen.getByRole('tab', { name: /datasets.tabColumns/ }))
    expect(await screen.findByText('internal_column')).toBeVisible()

    await user.click(screen.getByRole('tab', { name: 'datasets.tabSource' }))
    await user.selectOptions(screen.getByLabelText('datasource.catalog'), 'iceberg')
    expect(screen.getByLabelText('datasets.schema')).toHaveValue('')
    expect(screen.getByRole('combobox', { name: 'datasets.table' })).toBeDisabled()
    await screen.findByRole('option', { name: 'external' })
    await user.selectOptions(screen.getByLabelText('datasets.schema'), 'external')
    await waitFor(() => expect(screen.getByRole('combobox', { name: 'datasets.table' })).toBeEnabled())
    await user.click(screen.getByRole('combobox', { name: 'datasets.table' }))
    await user.click(screen.getByRole('option', { name: 'external_table' }))
    await user.click(screen.getByRole('tab', { name: /datasets.tabColumns/ }))
    expect(await screen.findByText('external_column')).toBeVisible()
    expect(screen.queryByText('internal_column')).toBeNull()
    expect(mocks.api.suggestDatasetColumns).toHaveBeenLastCalledWith(expect.objectContaining({
      dataSourceId: 'lake', catalog: 'iceberg', schema: 'external', table: 'external_table',
    }), expect.any(AbortSignal))
  })

  it('describes virtual SQL when moving from the editor to the columns tab', async () => {
    const user = userEvent.setup()
    const source = { id: 'warehouse', slug: 'warehouse', name: 'Warehouse', engine: 'postgresql' } as DataSource
    mocks.api.dataSourceSchemas.mockResolvedValue({ items: [] })
    mocks.api.suggestDatasetColumns.mockResolvedValue({ columns: [column] })
    mount({ dataset: null, sources: [source] })
    await user.selectOptions(screen.getByLabelText('datasets.kind'), 'virtual')
    const editor = await screen.findByLabelText('JSON editor')
    await user.click(editor)
    fireEvent.change(editor, { target: { value: 'SELECT 1 AS amount' } })
    expect(mocks.api.suggestDatasetColumns).not.toHaveBeenCalled()
    await user.click(screen.getByRole('tab', { name: /datasets.tabColumns/ }))
    expect(await screen.findByText('amount')).toBeVisible()
    expect(mocks.api.suggestDatasetColumns).toHaveBeenCalledWith({
      dataSourceId: 'warehouse', kind: 'virtual', statement: 'SELECT 1 AS amount',
    }, expect.any(AbortSignal))
  })

  it('finds measures by translations, tags and formulas while editing the original row', async () => {
    const user = userEvent.setup()
    const model = { ...dataset, measures: [
      dataset.measures[0],
      { name: 'units', expression: 'COUNT(*)', position: 1, description: { en: 'Accepted orders' },
        labels: { en: 'Units sold', zh: '销量' }, tags: ['Retail'] },
    ] }
    mocks.api.dataset.mockResolvedValue({ dataset: model })
    mount({ dataset: model })
    await waitFor(() => expect(screen.getByLabelText('datasets.name')).toHaveValue('Original'))
    await user.click(screen.getByRole('tab', { name: /datasets.tabMeasures/ }))
    const search = screen.getByLabelText('datasets.searchMeasures')
    for (const term of ['销量', 'retail', 'Accepted', 'count(']) {
      fireEvent.change(search, { target: { value: term } })
      expect(screen.getByText('Units sold')).toBeVisible()
      expect(screen.queryByDisplayValue('revenue')).toBeNull()
    }
    await user.click(screen.getByRole('button', { name: 'common.clear' }))
    expect(search).toHaveFocus()
    expect(screen.getByDisplayValue('revenue')).toBeVisible()
    await user.type(search, 'units')
    await user.click(screen.getByRole('button', { name: 'datasets.measureProperties · units' }))
    const drawer = within(screen.getByRole('dialog', { name: 'datasets.measureProperties' }))
    expect(drawer.getByLabelText('datasets.measureExpression')).toHaveValue('COUNT(*)')
    await user.click(drawer.getByRole('button', { name: 'common.close' }))
    await user.click(screen.getByRole('button', { name: 'datasets.remove · units' }))
    expect(screen.getByText('common.nothingMatches')).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'datasets.addMeasure' }))
    expect(search).toHaveValue('')
    expect(screen.getByDisplayValue('revenue')).toBeVisible()
    expect(screen.getByText('datasets.enterExpression')).toBeVisible()
  })

  it('prepares a bilingual percentile measure from the current schema and only writes it on save', async () => {
    const user = userEvent.setup()
    const source = { id: 'warehouse', slug: 'warehouse', name: 'Warehouse', engine: 'postgresql' } as DataSource
    const physical = { ...dataset, dataSourceId: source.id, kind: 'physical' as const, schema: 'public', table: 'orders',
      columns: [{ ...column, labels: { en: 'Price', zh: '价格' } }, { ...column, name: 'denied', aggregatable: false }],
      measures: [{ name: 'p95_amount', expression: 'MAX(amount)', description: {}, position: 0 }] }
    mocks.api.dataset.mockResolvedValue({ dataset: physical })
    mocks.api.dataSourceSchemas.mockResolvedValue({ items: [{ name: 'public' }] })
    mocks.api.dataSourceTables.mockResolvedValue({ items: [{ name: 'orders', schema: 'public' }] })
    mount({ dataset: physical, sources: [source] })
    await waitFor(() => expect(screen.getByLabelText('datasets.name')).toHaveValue('Original'))
    await user.click(screen.getByRole('tab', { name: /datasets.tabMeasures/ }))
    await user.click(screen.getByText('datasets.buildMeasure'))
    await user.click(screen.getByRole('combobox', { name: 'datasets.formulaField' }))
    expect(screen.queryByRole('option', { name: 'denied' })).toBeNull()
    await user.click(screen.getByRole('option', { name: 'Price' }))
    expect(screen.getByLabelText('dashboards.aggregate')).toHaveValue('')
    expect(screen.getByRole('button', { name: 'datasets.formulaGenerate' })).toBeDisabled()
    expect(screen.queryByLabelText('datasets.formulaPreview')).toBeNull()
    await user.selectOptions(screen.getByLabelText('dashboards.aggregate'), 'percentile(0.95)')
    await user.click(screen.getByRole('button', { name: 'datasets.formulaGenerate' }))
    const drawer = within(screen.getByRole('dialog', { name: 'datasets.measureProperties' }))
    expect(drawer.getByLabelText('datasets.measureExpression')).toHaveValue('PERCENTILE("amount", 0.95)')
    expect(mocks.api.updateDataset).not.toHaveBeenCalled()
    await user.click(drawer.getByRole('button', { name: 'common.close' }))
    expect(screen.getByDisplayValue('p95_amount_2')).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'common.save' }))
    expect(mocks.api.updateDataset).toHaveBeenCalledWith(dataset.id, expect.objectContaining({
      measures: [expect.objectContaining({ name: 'p95_amount' }), expect.objectContaining({
        name: 'p95_amount_2', expression: 'PERCENTILE("amount", 0.95)', labels: { en: 'P95 · Price', zh: 'P95 · 价格' },
      })],
    }))
  })

  it('filters a nested schema by purpose and text and clears both filters before adding a calculated field', async () => {
    const user = userEvent.setup()
    const fixture = { ...dataset, kind: 'virtual' as const, dataSourceId: 'warehouse', statement: 'SELECT payload FROM orders',
      columns: [{ ...column, name: 'payload', dataType: 'struct', aggregatable: false, fields: [
        { ...column, name: 'amount' }, { ...column, name: 'raw', aggregatable: false },
      ] }, { ...column, name: 'qty', labels: { en: 'Quantity' } }] }
    mocks.api.dataset.mockResolvedValue({ dataset: fixture })
    mount({ dataset: fixture })
    await user.click(await screen.findByRole('tab', { name: /datasets.tabColumns/ }))
    await user.click(await screen.findByRole('button', { name: /sql.fieldKind/ }))
    await user.click(screen.getByRole('menuitemradio', { name: 'datasets.flagAggregatable' }))
    const table = within(screen.getByRole('table'))
    expect(table.getByText('amount')).toBeVisible()
    expect(table.queryByText('raw')).toBeNull()
    await user.type(screen.getByLabelText('datasets.content.searchFields'), 'qty')
    expect(table.queryByText('amount')).toBeNull()
    await user.keyboard('{Escape}')
    expect(screen.getByLabelText('datasets.content.searchFields')).toHaveValue('')
    expect(table.getByText('amount')).toBeVisible()
    expect(table.queryByText('raw')).toBeNull()
    await user.type(screen.getByLabelText('datasets.content.searchFields'), 'qty')
    await user.click(screen.getByRole('button', { name: 'datasets.addCalculated' }))
    expect(await screen.findByRole('dialog', { name: 'datasets.addCalculated' })).toBeVisible()
    expect(screen.queryByText('datasets.removeFieldFilter')).toBeNull()
  })

  it('keeps identically named fields under array and map branches independent after a search and refresh', async () => {
    const user = userEvent.setup()
    const source = { id: 'lake', slug: 'lake', name: 'Lake', engine: 'starrocks' } as DataSource
    const node = { ...column, name: '', dimension: false, filterable: false, aggregatable: false }
    const cost = { ...node, name: 'cost' }
    const item = { ...node, dataType: 'struct', fields: [cost] }
    const columns = [
      { ...node, name: 'events', dataType: 'array', element: {
        ...node, dataType: 'map', key: { ...node, dataType: 'text' }, value: item,
      } },
      { ...node, name: 'bundles', dataType: 'array', element: item },
    ]
    const fixture = { ...dataset, kind: 'physical' as const, dataSourceId: source.id, schema: 'sales', table: 'orders', columns }
    mocks.api.dataset.mockResolvedValue({ dataset: fixture })
    mocks.api.dataSourceCatalogs.mockResolvedValue({ items: [] })
    mocks.api.dataSourceSchemas.mockResolvedValue({ items: [{ name: 'sales' }] })
    mocks.api.dataSourceTables.mockResolvedValue({ items: [{ schema: 'sales', name: 'orders' }] })
    mocks.api.suggestDatasetColumns.mockResolvedValue({ columns })
    mount({ dataset: fixture, sources: [source] })
    await user.click(await screen.findByRole('tab', { name: /datasets.tabColumns/ }))
    await user.type(screen.getByLabelText('datasets.content.searchFields'), 'cost')
    const costFlag = (path: string) => screen.getByRole('checkbox', { name: `datasets.flagAggregatable · ${path}` })
    await user.click(costFlag('bundles[].cost').closest('label')!)
    await user.click(screen.getByRole('button', { name: 'datasets.readColumns' }))
    await waitFor(() => expect(mocks.api.suggestDatasetColumns).toHaveBeenCalledOnce())
    expect(costFlag('events[]{value}.cost')).not.toBeChecked()
    expect(costFlag('bundles[].cost')).toBeChecked()
    await user.click(screen.getByRole('button', { name: 'common.save' }))
    const [events, bundles] = mocks.api.updateDataset.mock.calls[0][1].columns as DatasetColumn[]
    expect(events.element?.value?.fields?.[0]).toMatchObject({ name: 'cost', aggregatable: false })
    expect(bundles.element?.fields?.[0]).toMatchObject({ name: 'cost', aggregatable: true })
  })

  it('publishes Aggregate only from Access', async () => {
    const user = userEvent.setup()
    mount()
    await waitFor(() => expect(screen.getByLabelText('datasets.name')).toHaveValue('Original'))
    await user.click(screen.getByRole('tab', { name: 'datasets.tabAccess' }))
    await user.selectOptions(screen.getByLabelText('datasets.resultMode'), 'aggregate')
    await user.click(screen.getByRole('button', { name: 'common.save' }))
    expect(mocks.api.updateDataset).toHaveBeenCalledWith(dataset.id, expect.objectContaining({
      expectedVersion: 3, resultMode: 'aggregate',
    }))
  })

  it('inherits composite shard keys and saves a logical table in its sharded domain', async () => {
    const user = userEvent.setup()
    const east = { dataSourceId: 'east', datasource: 'east', database: 'sales', table: 'orders_00' }
    const west = { dataSourceId: 'west', datasource: 'west', database: 'sales', table: 'returns_00' }
    const group = { id: 'sales', name: 'Sales', description: '', datasetCount: 1, kind: 'sharded' as const,
      sharding: { keys: ['tenant_id', 'order_month'], tables: { orders: [east], returns: [west] } } }
    const routed: Dataset = { ...dataset, kind: 'physical', domainId: group.id, table: 'orders' }
    mocks.api.dataset.mockResolvedValue({ dataset: routed })
    mocks.api.suggestDatasetColumns.mockResolvedValue({ columns: [column] })
    mount({ dataset: routed, domains: [group] })
    const table = await screen.findByRole('combobox', { name: 'datasets.shardLogicalTable' })
    expect(screen.getByLabelText('datasets.domain')).toHaveValue('sales')
    expect(table).toHaveValue('orders')
    expect(screen.getByText('tenant_id, order_month')).toBeVisible()
    expect(screen.getByText('datasets.shardKeysPreview')).toBeVisible()
    await user.selectOptions(table, 'returns')
    await waitFor(() => expect(mocks.api.suggestDatasetColumns).toHaveBeenLastCalledWith(expect.objectContaining({
      dataSourceId: 'west', schema: 'sales', table: 'returns_00',
    }), expect.any(AbortSignal)))
    await user.click(screen.getByRole('button', { name: 'common.save' }))
    expect(mocks.api.updateDataset).toHaveBeenCalledWith(dataset.id, expect.objectContaining({
      domainId: group.id, table: 'returns', dataSourceId: '',
    }))
    expect(mocks.api.updateDataset.mock.calls[0][1]).not.toHaveProperty('shardKeys')
  })

  it('read-only mode disables sources, columns, measures, grants and imports while allowing expanded inspection', async () => {
    const user = userEvent.setup()
    mocks.api.dataset.mockResolvedValue({ dataset: { ...dataset, restricted: true } })
    mocks.api.datasetGrants.mockResolvedValue({ grants: [{ principalType: 'user', principalId: 'user-id', name: 'Reader' }] })
    mount({ canWrite: false })
    await waitFor(() => expect(screen.getByLabelText('datasets.name')).toHaveValue('Original'))
    expect(screen.getByLabelText('datasets.name')).toBeDisabled()
    expect(screen.getByLabelText('datasets.kind')).toBeDisabled()
    expect(screen.getByRole('button', { name: 'datasets.importFromFile' })).toBeDisabled()
    expect(screen.getByLabelText('datasets.columnName')).toBeDisabled()
    expect(screen.getByRole('button', { name: 'datasets.gridAddColumn' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'datasets.gridAddRow' })).toBeDisabled()
    await user.click(screen.getByRole('tab', { name: /datasets.tabColumns/ }))
    expect(screen.getByRole('button', { name: 'datasets.addCalculated' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'datasets.remove · amount' })).toBeDisabled()
    for (const input of within(screen.getByRole('table')).getAllByRole('checkbox')) expect(input).toBeDisabled()
    await user.click(screen.getByRole('button', { name: 'datasets.openColumnProperties' }))
    const drawer = within(screen.getByRole('dialog', { name: 'amount' }))
    expect(drawer.getByLabelText('datasets.displayName')).toBeDisabled()
    expect(drawer.queryByRole('button', { name: 'contentLanguage.addTranslation' })).not.toBeInTheDocument()
    await user.click(drawer.getByRole('button', { name: 'common.close' }))
    await user.click(screen.getByRole('tab', { name: /datasets.tabMeasures/ }))
    expect(screen.getByDisplayValue('revenue')).toBeDisabled()
    expect(screen.getByRole('button', { name: 'datasets.measureProperties · revenue' })).toHaveTextContent('SUM(amount)')
    expect(screen.getByRole('button', { name: 'datasets.addMeasure' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'datasets.remove · revenue' })).toBeDisabled()
    expect(screen.queryByText('datasets.buildMeasure')).toBeNull()
    await user.click(screen.getByRole('button', { name: 'datasets.measureProperties · revenue' }))
    const measureDrawer = within(screen.getByRole('dialog', { name: 'datasets.measureProperties' }))
    expect(measureDrawer.getByLabelText('datasets.displayName')).toBeDisabled()
    expect(measureDrawer.getByLabelText('datasets.measureExpression')).toHaveValue('SUM(amount)')
    expect(measureDrawer.getByLabelText('datasets.measureExpression')).toHaveAttribute('readonly')
    await user.click(measureDrawer.getByRole('button', { name: 'common.close' }))
    await user.click(screen.getByRole('tab', { name: 'datasets.tabAccess' }))
    await screen.findByText('Reader')
    for (const toggle of screen.getAllByRole('switch')) expect(toggle).toBeDisabled()
    expect(screen.getByRole('button', { name: 'datasource.grantRemove' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'datasets.addPerson' })).toBeDisabled()
    expect(mocks.api.listUsers).not.toHaveBeenCalled()
    expect(mocks.api.updateDataset).not.toHaveBeenCalled()
  })

  it('adds a translation tab and keeps unsaved names in each language when switching', async () => {
    const user = userEvent.setup()
    mount()
    await user.click(await screen.findByRole('tab', { name: /datasets.tabColumns/ }))
    await user.click(await screen.findByRole('button', { name: 'datasets.openColumnProperties' }))
    const drawer = within(screen.getByRole('dialog', { name: 'amount' }))
    const english = drawer.getByRole('tab', { name: /English/ })
    expect(english).toHaveAttribute('aria-selected', 'true')
    expect(drawer.queryByRole('tab', { name: '中文' })).not.toBeInTheDocument()
    await user.type(drawer.getByLabelText('datasets.displayName'), 'Amount')
    await user.click(drawer.getByRole('button', { name: 'contentLanguage.addTranslation' }))
    const chinese = drawer.getByRole('tab', { name: '中文' })
    expect(chinese).toHaveAttribute('aria-selected', 'true')
    await waitFor(() => expect(chinese).toHaveFocus())
    expect(drawer.getByLabelText('datasets.displayName')).toHaveAttribute('placeholder', 'Amount')
    await user.type(drawer.getByLabelText('datasets.displayName'), '金额')
    await user.click(chinese)
    await user.keyboard('{ArrowLeft}')
    expect(english).toHaveFocus()
    expect(drawer.getByLabelText('datasets.displayName')).toHaveValue('Amount')
    await user.keyboard('{ArrowRight}')
    expect(drawer.getByLabelText('datasets.displayName')).toHaveValue('金额')

    await user.click(drawer.getByRole('button', { name: 'common.close' }))
    await user.click(screen.getByRole('tab', { name: 'datasets.tabSource' }))
    expect(screen.queryByRole('combobox', { name: 'contentLanguage.defaultLanguage' })).not.toBeInTheDocument()
    await user.click(screen.getByRole('tab', { name: /datasets.tabColumns/ }))
    await user.click(screen.getByRole('button', { name: 'datasets.openColumnProperties' }))
    const reopened = within(screen.getByRole('dialog', { name: 'amount' }))
    expect(reopened.getByRole('tab', { name: /English.*contentLanguage.defaultLanguage/ })).toHaveAttribute('aria-selected', 'true')
    expect(reopened.getByLabelText('datasets.displayName')).toHaveValue('Amount')
    await user.click(reopened.getByRole('tab', { name: '中文' }))
    expect(reopened.getByLabelText('datasets.displayName')).toHaveValue('金额')
  })

  it('marks the platform language even when the dataset was created with another default', async () => {
    const user = userEvent.setup()
    mount({}, async () => ({ locale: 'zh', version: 2 }))
    await user.click(await screen.findByRole('tab', { name: /datasets.tabColumns/ }))
    await user.click(await screen.findByRole('button', { name: 'datasets.openColumnProperties' }))
    const drawer = within(screen.getByRole('dialog', { name: 'amount' }))
    const chinese = await drawer.findByRole('tab', { name: /中文.*contentLanguage.defaultLanguage/ })
    expect(chinese).toHaveTextContent(/^中文$/)
    expect(chinese).toHaveAttribute('aria-selected', 'true')
    expect(within(chinese).getByRole('img', { name: 'contentLanguage.defaultLanguage' })).toBeInTheDocument()
  })

  it.each(['physical', 'virtual'] as const)('read-only %s disables column discovery and SQL editing', async (kind) => {
    const user = userEvent.setup()
    mocks.api.dataset.mockResolvedValue({ dataset: { ...dataset, kind, statement: 'SELECT amount' } })
    mount({ canWrite: false })
    await waitFor(() => expect(screen.getByLabelText('datasets.name')).toHaveValue('Original'))
    if (kind === 'virtual') expect(await screen.findByLabelText('JSON editor')).toHaveAttribute('readonly')
    await user.click(screen.getByRole('tab', { name: /datasets.tabColumns/ }))
    expect(screen.getByRole('button', { name: 'datasets.readColumns' })).toBeDisabled()
    await user.click(screen.getByRole('button', { name: 'datasets.readColumns' }))
    expect(mocks.api.suggestDatasetColumns).not.toHaveBeenCalled()
  })

  it.each([
    { kind: 'epoch', unit: 's' },
    { kind: 'layout', layout: '20060102' },
  ])('saves the selected $kind encoding on a nested numeric time field', async (format) => {
    const user = userEvent.setup()
    const node = { ...column, name: '', dimension: false, filterable: false, aggregatable: false }
    const eventTime = { ...node, name: 'received_at' }
    const payload = { ...node, name: 'events', dataType: 'map',
      key: { ...node, dataType: 'text', nativeType: 'varchar' },
      value: { ...node, dataType: 'struct', fields: [eventTime] },
    }
    const fixture = { ...dataset, kind: 'virtual' as const, dataSourceId: 'warehouse',
      statement: 'SELECT events FROM source_events', columns: [payload] }
    mocks.api.dataset.mockResolvedValue({ dataset: fixture })
    mount({ dataset: fixture })
    await user.click(await screen.findByRole('tab', { name: /datasets.tabColumns/ }))
    expect(screen.getByTitle('map<text, struct>')).toBeVisible()
    expect(screen.queryByText('datasets.schemaKey')).toBeNull()
    const table = within(screen.getByRole('table'))
    expect(screen.getAllByRole('dialog')).toHaveLength(1)
    expect(table.queryByText('received_at')).toBeNull()
    const branch = table.getByRole('button', { name: 'datasets.toggleFieldChildren' })
    await user.click(branch)
    expect(branch).toHaveAttribute('aria-expanded', 'true')
    const mapKey = table.getByText('datasets.schemaKey').closest('tr')!
    expect(within(mapKey).queryByRole('checkbox')).toBeNull()
    await user.click(table.getAllByRole('button', { name: 'datasets.toggleFieldChildren' })[1])
    const rows = table.getAllByRole('row')
    const timeRow = within(table.getByText('received_at').closest('tr')!)
    await user.click(timeRow.getByRole('checkbox', { name: 'datasets.flagTemporal · events{value}.received_at' }))
    await user.click(timeRow.getByRole('checkbox', { name: 'datasets.flagAggregatable · events{value}.received_at' }))
    expect(screen.queryByRole('dialog', { name: 'received_at' })).toBeNull()
    const trigger = timeRow.getByRole('button', { name: 'datasets.openColumnProperties' })
    const editor = screen.getByRole('dialog', { name: fixture.name })
    await user.click(trigger)
    const properties = within(within(editor).getByRole('dialog', { name: 'received_at' }))
    expect(table.getAllByRole('row', { hidden: true })).toEqual(rows)
    expect(table.queryByLabelText('datasets.displayName')).toBeNull()
    expect(properties.queryByRole('checkbox', { name: 'datasets.flagTemporal' })).toBeNull()
    expect(properties.getByLabelText('datasets.timeEncoding')).toHaveValue('epoch')
    expect(properties.getByLabelText('datasets.timeEpochUnit')).toHaveValue('s')
    await user.keyboard('{Escape}')
    expect(screen.queryByRole('dialog', { name: 'received_at' })).toBeNull()
    expect(trigger).toHaveFocus()
    await user.click(branch)
    expect(branch).toHaveAttribute('aria-expanded', 'false')
    expect(table.queryByText('received_at')).toBeNull()
    await user.click(branch)
    await user.click(within(table.getByText('received_at').closest('tr')!).getByRole('button', { name: 'datasets.openColumnProperties' }))
    const reopened = within(screen.getByRole('dialog', { name: 'received_at' }))
    expect(reopened.queryByLabelText('datasets.timeLayout')).toBeNull()
    if (format.kind === 'layout') {
      await user.selectOptions(reopened.getByLabelText('datasets.timeEncoding'), 'layout')
      expect(reopened.queryByLabelText('datasets.timeEpochUnit')).toBeNull()
      await user.type(reopened.getByLabelText('datasets.timeLayout'), format.layout!)
    }
    await user.type(reopened.getByLabelText('datasets.displayName'), 'Received time')
    await user.type(reopened.getByLabelText('datasets.tags'), 'event, delivery')
    await user.click(reopened.getByRole('button', { name: 'common.close' }))
    await user.click(screen.getByRole('button', { name: 'common.save' }))
    expect(mocks.api.updateDataset).toHaveBeenCalledWith(fixture.id, expect.objectContaining({
      columns: [expect.objectContaining({
        key: expect.objectContaining({ name: '', dataType: 'text' }),
        value: expect.objectContaining({ fields: [expect.objectContaining({
          name: 'received_at', temporal: true, labels: { en: 'Received time' }, tags: ['event', 'delivery'],
          dimension: false, filterable: false, aggregatable: true, format,
        })] }),
      })],
    }))
  })

  it('management detail cache refreshes do not overwrite content being edited', async () => {
    const user = userEvent.setup()
    const view = mount()
    await waitFor(() => expect(screen.getByLabelText('datasets.name')).toHaveValue('Original'))
    await user.clear(screen.getByLabelText('datasets.name'))
    await user.type(screen.getByLabelText('datasets.name'), 'Draft')
    view.client.setQueryData(['dataset', 'management', dataset.id], { dataset: { ...dataset, name: 'Remote', version: 5 } })
    await waitFor(() => expect(screen.getByLabelText('datasets.name')).toHaveValue('Draft'))
    await user.click(screen.getByRole('button', { name: 'common.save' }))
    await waitFor(() => expect(mocks.api.updateDataset).toHaveBeenCalledWith(dataset.id, expect.objectContaining({ name: 'Draft', expectedVersion: 5 })))
  })

  it('does not query details, groups or grants while closed and stops reading lists after closing the access page', async () => {
    const user = userEvent.setup()
    const view = mount({ open: false })
    expect(mocks.api.dataset).not.toHaveBeenCalled()
    expect(mocks.api.listGroups).not.toHaveBeenCalled()
    expect(mocks.api.listUsers).not.toHaveBeenCalled()
    expect(mocks.api.datasetGrants).not.toHaveBeenCalled()
    view.rerenderEditor({ open: true })
    await waitFor(() => expect(screen.getByLabelText('datasets.name')).toHaveValue('Original'))
    await user.click(screen.getByRole('tab', { name: 'datasets.tabAccess' }))
    await user.click(screen.getByRole('switch', { name: 'datasets.access' }))
    await waitFor(() => expect(screen.getByRole('button', { name: 'datasets.addPerson' })).toBeEnabled())
    await user.click(screen.getByRole('button', { name: 'datasets.addPerson' }))
    await waitFor(() => expect(mocks.api.listUsers).toHaveBeenCalledOnce())
    view.rerenderEditor({ open: false })
    mocks.api.listUsers.mockClear()
    mocks.api.listGroups.mockClear()
    mocks.api.datasetGrants.mockClear()
    await view.client.invalidateQueries()
    expect(mocks.api.listUsers).not.toHaveBeenCalled()
    expect(mocks.api.listGroups).not.toHaveBeenCalled()
    expect(mocks.api.datasetGrants).not.toHaveBeenCalled()
  })

  it('saving blocks further input, duplicate submission, Escape and overlay closing while updating the management cache', async () => {
    const user = userEvent.setup()
    let resolve!: (result: { dataset: Dataset }) => void
    mocks.api.updateDataset.mockReturnValue(new Promise((done) => { resolve = done }))
    const view = mount()
    await waitFor(() => expect(screen.getByLabelText('datasets.name')).toHaveValue('Original'))
    await user.clear(screen.getByLabelText('datasets.name'))
    await user.type(screen.getByLabelText('datasets.name'), 'Edited')
    await user.click(screen.getByRole('button', { name: 'common.save' }))
    expect(screen.getByLabelText('datasets.name')).toBeDisabled()
    expect(screen.getByRole('button', { name: 'common.close' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'common.delete' })).toBeDisabled()
    await user.type(screen.getByLabelText('datasets.name'), 'Lost')
    await user.click(screen.getByRole('button', { name: 'common.save' }))
    await user.keyboard('{Escape}')
    fireEvent.mouseDown(document.querySelector('.overlay')!)
    expect(view.onClose).not.toHaveBeenCalled()
    expect(mocks.api.updateDataset).toHaveBeenCalledOnce()
    expect(mocks.api.updateDataset).toHaveBeenCalledWith(dataset.id, expect.objectContaining({ name: 'Edited', expectedVersion: 3 }))
    resolve({ dataset: { ...dataset, name: 'Edited', version: 4 } })
    await waitFor(() => expect(view.onSaved).toHaveBeenCalledOnce())
    expect(view.client.getQueryData(['dataset', 'management', dataset.id])).toEqual({ dataset: { ...dataset, name: 'Edited', version: 4 } })
    expect(view.client.getQueryData(['dataset', dataset.id])).toBeUndefined()
    expect(mocks.api.dataset).toHaveBeenCalledWith(dataset.id, { management: '1' })
  })

  it('failed grant saves preserve input and the saved version so retrying creation does not create a second dataset', async () => {
    const user = userEvent.setup()
    mocks.api.setDatasetGrants.mockRejectedValueOnce(new Error('grant failure'))
    const view = mount({ dataset: null })
    await user.type(screen.getByLabelText('datasets.name'), 'New dataset')
    await user.type(screen.getByLabelText('datasets.slug'), 'new-dataset')
    await user.click(screen.getByRole('tab', { name: 'datasets.tabAccess' }))
    await user.click(screen.getByRole('switch', { name: 'datasets.access' }))
    await user.click(screen.getByRole('button', { name: 'common.create' }))
    await screen.findByText('grant failure')
    expect(view.onSaved).not.toHaveBeenCalled()
    await user.click(screen.getByRole('tab', { name: 'datasets.tabSource' }))
    expect(screen.getByLabelText('datasets.name')).toHaveValue('New dataset')
    await user.click(screen.getByRole('button', { name: 'common.create' }))
    await waitFor(() => expect(view.onSaved).toHaveBeenCalledOnce())
    expect(mocks.api.createDataset).toHaveBeenCalledOnce()
    expect(mocks.api.updateDataset).toHaveBeenCalledWith(dataset.id, expect.objectContaining({ expectedVersion: 1, name: 'New dataset' }))
  })

  it('loads later pages of both people and groups in Access', async () => {
    const user = userEvent.setup()
    mocks.api.listGroups.mockImplementation(async ({ page = 1 }) => ({
      items: [{ id: `group-${page}`, name: `Group ${page}` }], total: 101, page, pageSize: 100,
    }))
    mocks.api.listUsers.mockImplementation(async ({ page = 1 }) => ({
      items: [{ id: `user-${page}`, name: `User ${page}` }], total: 101, page, pageSize: 100,
    }))
    mount()
    await waitFor(() => expect(screen.getByLabelText('datasets.name')).toHaveValue('Original'))
    expect(screen.queryByLabelText('datasets.group')).toBeNull()
    expect(mocks.api.listGroups).not.toHaveBeenCalled()
    await user.click(screen.getByRole('tab', { name: 'datasets.tabAccess' }))
    await user.click(screen.getByRole('switch', { name: 'datasets.access' }))
    await waitFor(() => expect(screen.getByRole('button', { name: 'datasets.addPerson' })).toBeEnabled())
    await user.click(screen.getByRole('button', { name: 'datasets.addPerson' }))
    await user.click(await screen.findByRole('button', { name: 'common.loadMore' }))
    await waitFor(() => expect(mocks.api.listUsers).toHaveBeenCalledWith({ page: 2, pageSize: 100 }))
    await waitFor(() => expect(mocks.api.listGroups).toHaveBeenCalledWith({ page: 2, pageSize: 100 }))
    await user.click(screen.getByRole('combobox', { name: 'datasets.addPerson' }))
    expect(within(screen.getByRole('listbox')).getByRole('option', { name: 'User 2' })).toBeInTheDocument()
    expect(within(screen.getByRole('listbox')).getByRole('option', { name: 'Group 2' })).toBeInTheDocument()
  })
})

describe('dataset JSON import boundaries', () => {
  it('merged file row values align with final column names instead of shifting with imported column order', async () => {
    const user = userEvent.setup()
    mount()
    await waitFor(() => expect(screen.getByLabelText('datasets.name')).toHaveValue('Original'))
    await user.click(screen.getByRole('button', { name: 'datasets.importFromFile' }))
    const file = datasetFileOf({ ...dataset, columns: [{ ...column, name: 'extra' }, column], rows: [[11, 22]] })
    fireEvent.change(screen.getByLabelText('datasets.importPasteHint'), { target: { value: JSON.stringify(file) } })
    await user.click(await screen.findByRole('button', { name: 'datasets.importApply' }))
    await user.click(screen.getByRole('button', { name: 'common.save' }))
    await waitFor(() => expect(mocks.api.updateDataset).toHaveBeenCalledWith(dataset.id, expect.objectContaining({ rows: [[22, 11]] })))
  })

  it('CSV reads completed after disabling or leaving the grid do not overwrite the table', async () => {
    let resolve!: (bytes: ArrayBuffer) => void
    const file = { arrayBuffer: () => new Promise<ArrayBuffer>((done) => { resolve = done }) }
    const onChange = vi.fn()
    const props = { columns: [column], rows: [[5]], onChange }
    const view = render(<TableGrid {...props} />)
    fireEvent.change(view.container.querySelector('input[type="file"]')!, { target: { files: [file] } })
    view.rerender(<TableGrid {...props} disabled />)
    resolve(new TextEncoder().encode('8').buffer)
    await Promise.resolve()
    expect(onChange).not.toHaveBeenCalled()
  })

  it('validates metadata, measures, boolean flags, display text and finite cells before invalid data enters forms', () => {
    const file = datasetFileOf(dataset)
    expect(parse(JSON.stringify(file)).dataset.rows).toEqual([[5]])
    for (const invalid of [null, [], { kind: file.kind }, { ...file, dataset: { ...file.dataset, name: 1 } },
      { ...file, dataset: { ...file.dataset, kind: 'unknown' } },
      { ...file, dataset: { ...file.dataset, measures: {} } },
      { ...file, dataset: { ...file.dataset, measures: [{ name: 1, expression: 'SUM(amount)' }] } },
      { ...file, dataset: { ...file.dataset, columns: [{ ...column, temporal: 'false' }] } },
      { ...file, dataset: { ...file.dataset, columns: [{ ...column, labels: { en: 3 } }] } },
      { ...file, dataset: { ...file.dataset, columns: [{ ...column, tags: 'tag' }] } },
      { ...file, dataset: { ...file.dataset, rows: [[{}]] } },
      { ...file, dataset: { ...file.dataset, rows: [[1, 2]] } },
    ]) expect(() => parse(JSON.stringify(invalid))).toThrow()
    expect(() => parse(JSON.stringify(file).replace('[[5]]', '[[1e999]]'))).toThrow()
    expect(() => parse('{')).toThrow('JSON: error.validationFailed')
  })

  it('limits nesting depth, anonymous roles, duplicate fields and row width while padding short rows', () => {
    const file = datasetFileOf(dataset)
    expect(parse(JSON.stringify({ ...file, dataset: { ...file.dataset, rows: [[]] } })).dataset.rows).toEqual([[null]])
    let nested: DatasetColumn = { ...column, name: '', dataType: 'text' }
    for (let depth = 0; depth < 65; depth++) nested = { ...column, name: '', dataType: 'array', element: nested }
    expect(() => parse(JSON.stringify({ ...file, dataset: { ...file.dataset, columns: [{ ...nested, name: 'root' }] } }))).toThrow('datasets.importSchemaDepth')
    expect(() => parse(JSON.stringify({ ...file, dataset: { ...file.dataset, columns: [column, { ...column, name: 'AMOUNT' }] } }))).toThrow('validation.nameTaken')
    expect(() => parse(JSON.stringify({ ...file, dataset: { ...file.dataset, columns: [{ ...column, dataType: 'array', element: column }] } }))).toThrow('datasets.importSchemaAnonymous')
  })

  it('associates localized import errors with the editor and blocks applying when disabled', async () => {
    const user = userEvent.setup()
    const onApply = vi.fn()
    const view = render(<DatasetImportSection open target={null} onApply={onApply} />)
    const editor = screen.getByLabelText('datasets.importPasteHint')
    fireEvent.change(editor, { target: { value: '{' } })
    await screen.findByText('JSON: error.validationFailed')
    expect(editor).toHaveAccessibleDescription('JSON: error.validationFailed')
    fireEvent.change(editor, { target: { value: JSON.stringify(datasetFileOf(dataset)) } })
    await screen.findByRole('button', { name: 'datasets.importApply' })
    expect(editor).not.toHaveAttribute('aria-invalid')
    view.rerender(<DatasetImportSection open target={null} onApply={onApply} disabled />)
    expect(editor).toHaveAttribute('readonly')
    expect(screen.getByRole('button', { name: 'datasets.importApply' })).toBeDisabled()
    await user.click(screen.getByRole('button', { name: 'datasets.importApply' }))
    expect(onApply).not.toHaveBeenCalled()
  })
})
