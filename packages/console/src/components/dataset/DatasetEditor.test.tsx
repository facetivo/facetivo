import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Dataset, DatasetColumn } from '../../types'
import { DatasetEditor } from './DatasetEditor'
import { TableGrid } from './TableGrid'
import { DatasetImportSection, datasetFileOf, parse } from './DatasetPort'

const mocks = vi.hoisted(() => ({
  t: (key: string) => key,
  push: vi.fn(),
  api: {
    dataset: vi.fn(),
    listGroups: vi.fn(),
    listUsers: vi.fn(),
    groupAccess: vi.fn(),
    datasetGrants: vi.fn(),
    createDataset: vi.fn(),
    updateDataset: vi.fn(),
    setDatasetGrants: vi.fn(),
    suggestDatasetColumns: vi.fn(),
  },
}))

vi.mock('../../i18n', () => ({
  useI18n: () => ({ t: mocks.t, locale: 'en', errorText: (error: Error) => error.message, fieldText: () => ({}) }),
}))
vi.mock('../../lib/api', () => ({ adminApi: mocks.api, ApiError: class extends Error { fields = {} } }))
vi.mock('../../lib/analytics', () => ({ press: vi.fn() }))
vi.mock('../../state/auth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('../../state/toast', () => ({ useToast: () => ({ push: mocks.push }) }))
vi.mock('../../lib/monaco', () => ({}))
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
  restricted: false, openToJoin: false, version: 3,
} as Dataset

beforeEach(() => {
  vi.resetAllMocks()
  mocks.api.dataset.mockResolvedValue({ dataset })
  mocks.api.listGroups.mockImplementation(async ({ page = 1 }) => ({ items: [], total: 0, page, pageSize: 100 }))
  mocks.api.listUsers.mockImplementation(async ({ page = 1 }) => ({ items: [], total: 0, page, pageSize: 100 }))
  mocks.api.groupAccess.mockResolvedValue({ group: { id: 'group-id', name: 'Group' } })
  mocks.api.datasetGrants.mockResolvedValue({ grants: [] })
  mocks.api.updateDataset.mockImplementation(async (_id, payload) => ({ dataset: { ...dataset, ...payload, version: 4 } }))
  mocks.api.createDataset.mockImplementation(async (payload) => ({ dataset: { ...dataset, ...payload, version: 1 } }))
  mocks.api.setDatasetGrants.mockResolvedValue({ grants: [] })
})

function mount(props: Partial<Parameters<typeof DatasetEditor>[0]> = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } })
  const onClose = vi.fn()
  const onSaved = vi.fn()
  const options = { open: true, dataset, sources: [], onClose, onSaved, onDelete: vi.fn(), ...props }
  const view = render(<QueryClientProvider client={client}><DatasetEditor {...options} /></QueryClientProvider>)
  return {
    ...view, client, onClose, onSaved,
    rerenderEditor: (changes: Partial<Parameters<typeof DatasetEditor>[0]>) => view.rerender(
      <QueryClientProvider client={client}><DatasetEditor {...options} {...changes} /></QueryClientProvider>,
    ),
  }
}

describe('dataset editing permissions and saving', () => {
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
    expect(screen.getByRole('button', { name: 'datasets.remove' })).toBeDisabled()
    for (const input of screen.getAllByRole('checkbox')) expect(input).toBeDisabled()
    await user.click(screen.getByRole('button', { name: 'datasets.columnProperties' }))
    expect(screen.getByLabelText('datasets.displayName')).toBeDisabled()
    await user.click(screen.getByRole('tab', { name: /datasets.tabMeasures/ }))
    expect(screen.getByDisplayValue('revenue')).toBeDisabled()
    expect(screen.getByDisplayValue('SUM(amount)')).toBeDisabled()
    expect(screen.getByRole('button', { name: 'datasets.addMeasure' })).toBeDisabled()
    await user.click(screen.getByRole('button', { name: 'datasets.measureProperties' }))
    expect(screen.getByLabelText('datasets.displayName')).toBeDisabled()
    await user.click(screen.getByRole('tab', { name: 'datasets.tabAccess' }))
    await screen.findByText('Reader')
    for (const toggle of screen.getAllByRole('switch')) expect(toggle).toBeDisabled()
    expect(screen.getByRole('button', { name: 'datasets.remove' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'datasets.addPerson' })).toBeDisabled()
    expect(mocks.api.listUsers).not.toHaveBeenCalled()
    expect(mocks.api.updateDataset).not.toHaveBeenCalled()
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

  it('management detail cache refreshes do not overwrite content being edited', async () => {
    const user = userEvent.setup()
    const view = mount()
    await waitFor(() => expect(screen.getByLabelText('datasets.name')).toHaveValue('Original'))
    await user.clear(screen.getByLabelText('datasets.name'))
    await user.type(screen.getByLabelText('datasets.name'), 'Draft')
    view.client.setQueryData(['dataset', 'management', dataset.id], { dataset: { ...dataset, name: 'Remote', version: 5 } })
    await waitFor(() => expect(screen.getByLabelText('datasets.name')).toHaveValue('Draft'))
    await user.click(screen.getByRole('button', { name: 'common.saveChanges' }))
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
    await user.click(screen.getByRole('button', { name: 'common.saveChanges' }))
    expect(screen.getByLabelText('datasets.name')).toBeDisabled()
    expect(screen.getByRole('button', { name: 'common.close' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'common.delete' })).toBeDisabled()
    await user.type(screen.getByLabelText('datasets.name'), 'Lost')
    await user.click(screen.getByRole('button', { name: 'common.saveChanges' }))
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
    await user.click(screen.getByRole('button', { name: 'datasets.new' }))
    await screen.findByText('grant failure')
    expect(view.onSaved).not.toHaveBeenCalled()
    await user.click(screen.getByRole('tab', { name: 'datasets.tabSource' }))
    expect(screen.getByLabelText('datasets.name')).toHaveValue('New dataset')
    await user.click(screen.getByRole('button', { name: 'datasets.new' }))
    await waitFor(() => expect(view.onSaved).toHaveBeenCalledOnce())
    expect(mocks.api.createDataset).toHaveBeenCalledOnce()
    expect(mocks.api.updateDataset).toHaveBeenCalledWith(dataset.id, expect.objectContaining({ expectedVersion: 1, name: 'New dataset' }))
  })

  it('group and grant lists offer the next page instead of treating the first page as complete', async () => {
    const user = userEvent.setup()
    mocks.api.listGroups.mockImplementation(async ({ page = 1 }) => ({
      items: [{ id: `group-${page}`, name: `Group ${page}` }], total: 101, page, pageSize: 100,
    }))
    mocks.api.listUsers.mockImplementation(async ({ page = 1 }) => ({
      items: [{ id: `user-${page}`, name: `User ${page}` }], total: 101, page, pageSize: 100,
    }))
    mount()
    await waitFor(() => expect(screen.getByLabelText('datasets.name')).toHaveValue('Original'))
    await user.click(await screen.findByRole('button', { name: 'common.loadMore' }))
    await waitFor(() => expect(mocks.api.listGroups).toHaveBeenCalledWith(expect.objectContaining({ mine: '1', page: 2 })))
    await user.click(screen.getByRole('tab', { name: 'datasets.tabAccess' }))
    await user.click(screen.getByRole('switch', { name: 'datasets.access' }))
    await waitFor(() => expect(screen.getByRole('button', { name: 'datasets.addPerson' })).toBeEnabled())
    await user.click(screen.getByRole('button', { name: 'datasets.addPerson' }))
    await user.click(await screen.findByRole('button', { name: 'common.loadMore' }))
    await waitFor(() => expect(mocks.api.listUsers).toHaveBeenCalledWith({ page: 2, pageSize: 100 }))
    await user.click(screen.getByRole('combobox', { name: 'datasets.addPerson' }))
    expect(within(screen.getByRole('listbox')).getByRole('option', { name: 'User 2' })).toBeInTheDocument()
  })
})

describe('dataset JSON import boundaries', () => {
  it('merged file row values align with final column names instead of shifting with imported column order', async () => {
    const user = userEvent.setup()
    mount()
    await waitFor(() => expect(screen.getByLabelText('datasets.name')).toHaveValue('Original'))
    await user.click(screen.getByRole('button', { name: 'datasets.importFromFile' }))
    const file = datasetFileOf({ ...dataset, columns: [{ ...column, name: 'extra' }, column], rows: [[11, 22]] })
    fireEvent.change(screen.getByLabelText('JSON editor'), { target: { value: JSON.stringify(file) } })
    await user.click(await screen.findByRole('button', { name: 'datasets.importApply' }))
    await user.click(screen.getByRole('button', { name: 'common.saveChanges' }))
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

  it('import errors reuse localized messages while disabled state blocks import and reuses theme border styles', async () => {
    const user = userEvent.setup()
    const onApply = vi.fn()
    const view = render(<DatasetImportSection target={null} onApply={onApply} />)
    await user.click(screen.getByRole('button', { name: 'datasets.importFromFile' }))
    fireEvent.change(screen.getByLabelText('JSON editor'), { target: { value: '{' } })
    await screen.findByText('JSON: error.validationFailed')
    fireEvent.change(screen.getByLabelText('JSON editor'), { target: { value: JSON.stringify(datasetFileOf(dataset)) } })
    await screen.findByRole('button', { name: 'datasets.importApply' })
    expect(screen.getByLabelText('JSON editor').parentElement).toHaveClass('sql-editor')
    expect(screen.getByLabelText('JSON editor').parentElement).not.toHaveAttribute('style')
    view.rerender(<DatasetImportSection target={null} onApply={onApply} disabled />)
    expect(screen.getByLabelText('JSON editor')).toHaveAttribute('readonly')
    expect(screen.getByRole('button', { name: 'datasets.importApply' })).toBeDisabled()
    await user.click(screen.getByRole('button', { name: 'datasets.importApply' }))
    expect(onApply).not.toHaveBeenCalled()
  })
})
