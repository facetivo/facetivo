import '@testing-library/jest-dom/vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useEffect, useRef, useState, type ChangeEvent } from 'react'
import { afterEach, expect, it, vi } from 'vitest'
import { ApiError } from '../../lib/api'
import { I18nProvider } from '../../i18n'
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
  await user.click(await screen.findByText('Details', { selector: 'summary' }))
  await user.click(screen.getByRole('button', { name: 'Load into editor' }))
  expect(editor()).toHaveValue(historicalSQL)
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
