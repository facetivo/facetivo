import '@testing-library/jest-dom/vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { afterEach, expect, it, vi } from 'vitest'
import { I18nProvider } from '../../i18n'
import { SQLWorkbench, type SQLWorkbenchAPI } from './SQLWorkbench'

vi.mock('./SQLEditor', () => ({ default: () => <textarea aria-label="SQL editor" /> }))

afterEach(() => {
  vi.unstubAllGlobals()
  localStorage.clear()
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
