import '@testing-library/jest-dom/vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useEffect, useRef, useState, type ChangeEvent } from 'react'
import { afterEach, expect, it, vi } from 'vitest'
import { ApiError } from '../../lib/api'
import { I18nProvider } from '../../i18n'
import type { SQLRun } from '../../types'
import { SQLWorkbench, type SQLWorkbenchAPI } from './SQLWorkbench'

vi.mock('./SQLEditor', () => ({
  default: function SQLTestEditor({ value, onChange, onReady }: {
    value: string; onChange: (value: string) => void; onReady: (editor: unknown) => void
  }) {
    const element = useRef<HTMLTextAreaElement>(null)
    const focused = useRef(false)
    useEffect(() => {
      const current = element.current
      if (!current) return
      const caret = () => ({ from: current.selectionStart, to: current.selectionEnd, intentional: focused.current })
      onReady({
        selection: caret,
        insert: (text: string, { from, to } = caret()) => onChange(current.value.slice(0, from) + text + current.value.slice(to)),
        reveal: (offset: number) => { current.focus(); current.setSelectionRange(offset, offset) },
      })
    }, [onReady, onChange])
    return <textarea ref={element} aria-label="SQL editor" value={value} onFocus={() => { focused.current = true }}
      onChange={(event: ChangeEvent<HTMLTextAreaElement>) => onChange(event.target.value)} />
  },
}))

afterEach(() => {
  vi.unstubAllGlobals()
  localStorage.clear()
})

const fakeAPI = (): SQLWorkbenchAPI => ({
  submit: vi.fn(), list: vi.fn().mockResolvedValue({ items: [] }), run: vi.fn(), result: vi.fn(), cancel: vi.fn(),
})

const storedRun = (overrides: Partial<SQLRun> = {}): SQLRun => ({
  id: 'stored-run', sql: 'SELECT count(*) FROM orders', script: false, maxRows: 500, timeoutSeconds: 30,
  status: 'succeeded', queuedAt: '2000-01-01T00:00:00Z', resultsTruncated: false, ...overrides,
})

const expiredAt = '2000-01-01T01:00:00Z'

function renderStoredRun(run: SQLRun, api = fakeAPI()) {
  vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() }))
  localStorage.setItem('facetivo.locale', 'en')
  vi.mocked(api.run).mockResolvedValue({ run })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={client}><I18nProvider>
    <SQLWorkbench title="SQL workspace" scopeKey="test" runID={run.id} openRun={() => {}} api={api} dialect="dataset"
      target={null} completions={[]} initialSQL={run.sql} catalog={() => null} />
  </I18nProvider></QueryClientProvider>)
  return api
}

it.each(['failed', 'timed_out', 'interrupted', 'cancelled'] as const)('does not label a %s run as an expired preview', async (status) => {
  renderStoredRun(storedRun({ status, expiresAt: expiredAt,
    error: { code: 'query_failed', message: 'Unknown column gross_sales' } }))
  expect(await screen.findByRole('alert')).toHaveTextContent('Unknown column gross_sales')
  expect(screen.queryByText('The retained result has expired.')).toBeNull()
})

it('preserves an error result after its retention deadline', async () => {
  renderStoredRun(storedRun({ status: 'failed', expiresAt: expiredAt, results: [{
    position: 0, kind: 'error', rowCount: 0, truncated: false,
    error: { code: 'query_failed', message: 'Unknown column gross_sales' },
  }] }))
  expect(await screen.findByRole('alert')).toHaveTextContent('Unknown column gross_sales')
  expect(screen.queryByText('The engine stopped the script here.')).toBeNull()
  expect(screen.queryByText('The retained result has expired.')).toBeNull()
})

it.each([true, false])('reports an expired successful preview with or without cached result metadata (%s)', async (cached) => {
  const api = renderStoredRun(storedRun({ expiresAt: expiredAt, results: cached ? [{
    position: 0, kind: 'table', columns: ['count'], rowCount: 1, truncated: false,
  }] : undefined }))
  expect(await screen.findByText('The retained result has expired.')).toBeVisible()
  expect(api.result).not.toHaveBeenCalled()
})

it('handles expiry between reading run metadata and fetching the first result page', async () => {
  const api = fakeAPI()
  vi.mocked(api.result).mockRejectedValue(new ApiError(410, { code: 'sql_result_expired', message: 'Expired' }))
  renderStoredRun(storedRun({ results: [{ position: 0, kind: 'table', columns: ['count'], rowCount: 1, truncated: false }] }), api)
  expect(await screen.findByText('The retained result has expired.')).toBeVisible()
  expect(screen.queryByRole('table')).toBeNull()
  expect(screen.queryByRole('button', { name: 'Retry' })).toBeNull()
  expect(api.result).toHaveBeenCalledTimes(1)
})

it('keeps ordinary page errors retryable without submitting the SQL again', async () => {
  const api = fakeAPI()
  vi.mocked(api.result).mockRejectedValue(new ApiError(503, { code: 'unavailable', message: 'Unavailable' }))
  renderStoredRun(storedRun({ results: [{ position: 0, kind: 'table', columns: ['count'], rowCount: 1, truncated: false }] }), api)
  const retry = await screen.findByRole('button', { name: 'Retry' })
  expect(api.result).toHaveBeenCalledTimes(1)
  await userEvent.setup().click(retry)
  await waitFor(() => expect(api.result).toHaveBeenCalledTimes(2))
  expect(api.submit).not.toHaveBeenCalled()
})

it('keeps command completion visible after its retention deadline', async () => {
  renderStoredRun(storedRun({ expiresAt: expiredAt, results: [{
    position: 0, kind: 'command', command: 'CREATE TABLE', rowCount: 0, truncated: false,
  }] }))
  expect(await screen.findByText('CREATE TABLE')).toBeVisible()
  expect(screen.queryByText('The retained result has expired.')).toBeNull()
})

it('shows the latest run status in history while the list still has a queued entry', async () => {
  const run = storedRun({ sql: 'SELECT count(*) FROM sales_orders', status: 'failed',
    error: { code: 'query_failed', message: 'Unknown table' } })
  const api = renderStoredRun(run)
  vi.mocked(api.list).mockResolvedValue({ items: [{ ...run, status: 'queued' }] })
  await screen.findByRole('alert')
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'My queries' }))
  const item = await screen.findByRole('button', { name: /SELECT count/ })
  expect(item).toHaveAttribute('aria-current', 'true')
  expect(within(item).getByText('Failed')).toBeVisible()
  expect(item.querySelector('time')).toHaveAttribute('datetime', run.queuedAt)
  expect(item.querySelector('code')?.textContent).toBe(run.sql)
  await user.click(screen.getByRole('button', { name: 'Details' }))
  expect(screen.getByLabelText('Submitted SQL')).toHaveTextContent(run.sql)
  expect(screen.getByRole('alert')).toHaveTextContent('Unknown table')
  expect(screen.queryByRole('button', { name: 'Load into editor' })).toBeNull()
})

it('distinguishes a selected statement from a later edit to the same draft', async () => {
  vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() }))
  localStorage.setItem('facetivo.locale', 'en')
  const api = fakeAPI()
  const run = storedRun()
  const draft = run.sql + ';\nSELECT 2'
  vi.mocked(api.submit).mockResolvedValue({ run })
  vi.mocked(api.run).mockResolvedValue({ run })
  const user = userEvent.setup()
  function Host() {
    const [runID, setRunID] = useState('')
    return <SQLWorkbench title="SQL workspace" scopeKey="test" runID={runID} openRun={setRunID} api={api} dialect="dataset"
      target={null} completions={[]} initialSQL={draft} catalog={() => null} />
  }
  render(<QueryClientProvider client={new QueryClient()}><I18nProvider><Host /></I18nProvider></QueryClientProvider>)
  const editor = await screen.findByRole<HTMLTextAreaElement>('textbox', { name: 'SQL editor' })
  editor.setSelectionRange(0, run.sql.length)
  await user.click(screen.getByRole('button', { name: 'Run' }))
  expect(await screen.findByText('Ran part of the SQL')).toBeVisible()
  expect(api.submit).toHaveBeenCalledWith(expect.objectContaining({ sql: run.sql, script: false }))
  expect(editor).toHaveValue(draft)
  await user.type(editor, '0')
  expect(screen.getByText('Query differs from editor')).toBeVisible()
  expect(screen.queryByText('Ran part of the SQL')).toBeNull()
  expect(api.submit).toHaveBeenCalledTimes(1)
})

it('opens compact history with the keyboard and returns focus to results without replacing authored SQL', async () => {
  vi.stubGlobal('matchMedia', () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }))
  localStorage.setItem('facetivo.locale', 'en')
  const api = fakeAPI()
  const run = storedRun()
  vi.mocked(api.list).mockResolvedValue({ items: [run] })
  vi.mocked(api.run).mockResolvedValue({ run })
  const user = userEvent.setup()
  function Host() {
    const [runID, setRunID] = useState('')
    return <SQLWorkbench title="SQL workspace" scopeKey="test" runID={runID} openRun={setRunID} api={api} dialect="dataset"
      target={null} completions={[]} initialSQL="SELECT amount FROM orders" catalog={() => null} />
  }
  render(<QueryClientProvider client={new QueryClient()}><I18nProvider><Host /></I18nProvider></QueryClientProvider>)
  const editor = await screen.findByRole('textbox', { name: 'SQL editor' })
  await user.type(editor, ' LIMIT 7')
  const trigger = screen.getByRole('button', { name: 'My queries' })
  trigger.focus()
  await user.keyboard('{Enter}')
  const history = screen.getByRole('complementary', { name: 'My queries' })
  expect(history).toHaveFocus()
  const item = await within(history).findByRole('button', { name: /SELECT count/ })
  await user.tab()
  expect(item).toHaveFocus()
  await user.keyboard('{Enter}')
  expect(trigger).toHaveAttribute('aria-pressed', 'false')
  expect(screen.queryByRole('complementary', { name: 'My queries' })).toBeNull()
  expect(screen.getByRole('heading', { name: 'Results' }).parentElement).toHaveFocus()
  expect(editor).toHaveValue('SELECT amount FROM orders LIMIT 7')
  expect(await screen.findByText('Query differs from editor')).toBeVisible()
  expect(api.submit).not.toHaveBeenCalled()
})

it('replaces an untouched starter across scopes, preserving authored SQL until explicitly loading history', async () => {
  vi.stubGlobal('matchMedia', () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }))
  localStorage.setItem('facetivo.locale', 'en')
  const api = fakeAPI()
  const historicalSQL = 'SELECT sales FROM annual_tab'
  const storedRun = { id: 'history-record', sql: historicalSQL, domainId: 'annual', maxRows: 100, status: 'succeeded', queuedAt: '2026-12-03T00:00:00Z' }
  vi.mocked(api.list).mockResolvedValue({ items: [storedRun] } as Awaited<ReturnType<SQLWorkbenchAPI['list']>>)
  vi.mocked(api.run).mockResolvedValue({ run: storedRun } as Awaited<ReturnType<SQLWorkbenchAPI['run']>>)
  const user = userEvent.setup()
  function Host() {
    const [domain, setDomain] = useState<string>('sales')
    const [runID, setRunID] = useState('')
    return <SQLWorkbench title="SQL workspace" scopeKey="test" runID={runID} openRun={setRunID} api={api} dialect="dataset"
      target={<button type="button" onClick={() => setDomain(domain === 'sales' ? 'inventory' : 'sales')}>Switch scope</button>}
      domainId={domain} initialSQL={domain === 'sales' ? 'SELECT amount FROM orders' : ''} onLoadRun={(run) => setDomain(run.domainId ?? '')}
      catalog={() => null} completions={[]} />
  }
  render(<QueryClientProvider client={new QueryClient()}><I18nProvider><Host /></I18nProvider></QueryClientProvider>)
  const editor = () => screen.getByRole('textbox', { name: 'SQL editor' })
  const switchScope = screen.getByRole('button', { name: 'Switch scope' })
  expect(editor()).toHaveValue('SELECT amount FROM orders')
  await user.click(switchScope)
  expect(editor()).toHaveValue('')
  expect(screen.getByRole('button', { name: 'Run' })).toBeDisabled()
  await user.click(switchScope)
  await user.type(editor(), ' LIMIT 2')
  await user.click(switchScope)
  expect(editor()).toHaveValue('SELECT amount FROM orders LIMIT 2')
  expect(screen.getByText(/This SQL was written in a different scope/)).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'My queries' }))
  await user.click(await screen.findByRole('button', { name: new RegExp(historicalSQL) }))
  expect(editor()).toHaveValue('SELECT amount FROM orders LIMIT 2')
  const details = await screen.findByRole('button', { name: 'Details', expanded: false })
  await user.click(details)
  expect(details).toHaveAttribute('aria-expanded', 'true')
  expect(screen.getByLabelText('Submitted SQL')).toHaveTextContent(historicalSQL)
  await user.click(screen.getByRole('button', { name: 'Load into editor' }))
  expect(editor()).toHaveValue(historicalSQL)
  expect(details).toHaveAttribute('aria-expanded', 'false')
  expect(screen.queryByText('Query differs from editor')).toBeNull()
  expect(api.submit).not.toHaveBeenCalled()
  expect(screen.getByRole('combobox', { name: 'Preview rows' })).toHaveValue('100')
  expect(screen.queryByText(/This SQL was written in a different scope/)).toBeNull()
})

it('returns compact field insertion to the editor and preserves an intentional selection', async () => {
  vi.stubGlobal('matchMedia', () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }))
  localStorage.setItem('facetivo.locale', 'en')
  const initialSQL = 'SELECT one\nFROM orders'
  const client = new QueryClient()
  const user = userEvent.setup()
  render(<QueryClientProvider client={client}><I18nProvider>
    <SQLWorkbench title="SQL workspace" scopeKey="test" runID="" openRun={() => {}} api={fakeAPI()} dialect="dataset"
      target={null} completions={[]} initialSQL={initialSQL} catalog={(insert) => <button type="button"
        onClick={() => insert('two', { from: 10, to: 10, text: ', two' })}>Insert two</button>} />
  </I18nProvider></QueryClientProvider>)
  const catalog = screen.getByRole('button', { name: 'Catalog' })
  await user.click(catalog)
  await user.click(screen.getByRole('button', { name: 'Insert two' }))
  const editor = await screen.findByRole<HTMLTextAreaElement>('textbox', { name: 'SQL editor' })
  expect(editor).toHaveValue('SELECT one, two\nFROM orders')
  await waitFor(() => expect(editor).toHaveFocus())
  expect(catalog).toHaveAttribute('aria-pressed', 'false')
  editor.setSelectionRange(7, 10)
  await user.click(catalog)
  await user.click(screen.getByRole('button', { name: 'Insert two' }))
  expect(editor).toHaveValue('SELECT two, two\nFROM orders')
  expect(catalog).toHaveAttribute('aria-pressed', 'false')
})

it('keeps directory state when switching compact SQL panels', async () => {
  vi.stubGlobal('matchMedia', () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }))
  localStorage.setItem('facetivo.locale', 'en')
  const api: SQLWorkbenchAPI = {
    submit: vi.fn(), list: vi.fn().mockResolvedValue({ items: [] }), run: vi.fn(), result: vi.fn(), cancel: vi.fn(),
  }
  const client = new QueryClient()
  const user = userEvent.setup()
  function Catalog() {
    const [filter, setFilter] = useState('')
    return <input aria-label="Filter catalog" value={filter} onChange={(event) => setFilter(event.target.value)} />
  }
  render(<QueryClientProvider client={client}><I18nProvider>
    <SQLWorkbench title="SQL workspace" scopeKey="test" runID="" openRun={() => {}} api={api} dialect="dataset"
      target={null} completions={[]} catalog={() => <Catalog />} />
  </I18nProvider></QueryClientProvider>)

  const catalog = screen.getByRole('button', { name: 'Catalog', pressed: false })
  const history = screen.getByRole('button', { name: 'My queries', pressed: false })
  await user.click(catalog)
  const filter = within(screen.getByRole('complementary', { name: 'Catalog' })).getByRole('textbox')
  await user.type(filter, 'leads')
  await user.click(history)
  expect(screen.queryByRole('complementary', { name: 'Catalog' })).toBeNull()
  expect(screen.getByRole('complementary', { name: 'My queries' })).toBeVisible()
  await user.click(catalog)
  expect(screen.queryByRole('complementary', { name: 'My queries' })).toBeNull()
  expect(screen.getByRole('textbox', { name: 'Filter catalog' })).toBe(filter)
  expect(filter).toHaveValue('leads')
  filter.focus()
  await user.keyboard('{Escape}')
  expect(catalog).toHaveFocus()
})

it('locates a widening OR within selected SQL and clears its guidance after an edit', async () => {
  vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() }))
  localStorage.setItem('facetivo.locale', 'en')
  const api = fakeAPI()
  vi.mocked(api.submit).mockRejectedValue(new ApiError(422, {
    code: 'metric_constraint_unsatisfied', message: 'condition required', details: { violations: [{
      reason: 'widened', issue: 'or', dataset: 'sales', metric: 'received', mode: 'all', conditions: ['paid_only'],
      line: 3, column: 3,
    }] },
  }))
  const statement = 'SELECT @received FROM sales\nWHERE @paid_only\n  OR quantity > 2'
  const sql = 'SELECT 1 FROM sales;\n    ' + statement
  const user = userEvent.setup()
  render(<QueryClientProvider client={new QueryClient()}><I18nProvider>
    <SQLWorkbench title="SQL workspace" scopeKey="test" runID="" openRun={() => {}} api={api} dialect="dataset"
      target={null} completions={[]} initialSQL={sql} catalog={() => null} />
  </I18nProvider></QueryClientProvider>)
  const editor = await screen.findByRole<HTMLTextAreaElement>('textbox', { name: 'SQL editor' })
  editor.setSelectionRange(sql.indexOf('    '), sql.length)
  await user.click(screen.getByRole('button', { name: 'Run' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('@received requires @paid_only. This OR')
  expect(api.submit).toHaveBeenCalledWith(expect.objectContaining({ sql: statement }))
  await user.click(screen.getByRole('button', { name: 'Go to error' }))
  expect(editor.selectionStart).toBe(sql.indexOf('OR'))
  await user.keyboard('{Delete}{Delete}AND')
  expect(screen.queryByRole('alert')).toBeNull()
})
