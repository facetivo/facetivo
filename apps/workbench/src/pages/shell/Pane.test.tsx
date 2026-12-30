import { act, fireEvent, render, screen } from '@testing-library/react'
import { StrictMode } from 'react'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'
import { PanelResize, PanelSearch, useContainerWidth, usePanelResize, WorkPane } from './Pane'

const display = vi.hoisted(() => ({ phone: false }))
vi.mock('./Shell', () => ({ useShell: () => ({ phone: display.phone }) }))
beforeEach(() => {
  localStorage.clear()
  display.phone = false
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: 1440 })
})
const wrap = (node: React.ReactNode) => <QueryClientProvider client={new QueryClient()}><I18nProvider><MemoryRouter initialEntries={['/s/me/doc/id']}>{node}</MemoryRouter></I18nProvider></QueryClientProvider>
const pane = () => <WorkPane label="Documents" listHref="/s/me/doc" detailSelected open onOpenChange={vi.fn()} panel={<span>Document list</span>} head={<h1>Page title</h1>}><p>Editor content</p></WorkPane>

it('reconnects container measurement after StrictMode effect replay', () => {
  const active = new Set<(entries: { contentRect: { width: number } }[]) => void>()
  vi.stubGlobal('ResizeObserver', class {
    constructor(private callback: (entries: { contentRect: { width: number } }[]) => void) {}
    observe() { active.add(this.callback) }
    disconnect() { active.delete(this.callback) }
  })
  function Container() {
    const { ref, width } = useContainerWidth<HTMLDivElement>()
    return <div ref={ref}>{width}</div>
  }
  const view = render(<StrictMode><Container /></StrictMode>)
  expect(active.size).toBe(1)
  act(() => active.forEach(callback => callback([{ contentRect: { width: 600 } }])))
  expect(screen.getByText('600')).toBeVisible()
  view.unmount()
  expect(active.size).toBe(0)
})

it('allows keyboard adjustment of the page-owned list width without replacing the editor', () => {
  render(wrap(pane()))
  const handle = screen.getByRole('separator', { name: 'Documents' })
  expect(screen.getByRole('button', { name: 'Hide Documents' }).closest('.wb-directory-commands')).not.toBeNull()
  expect(handle).toHaveAttribute('aria-valuenow', '280')
  fireEvent.keyDown(handle, { key: 'ArrowRight' })
  expect(handle).toHaveAttribute('aria-valuenow', '296')
  expect(document.querySelector('main')?.style.getPropertyValue('--pane-width')).toBe('296px')
  expect(screen.getByText('Editor content')).toBeVisible()
  fireEvent.keyDown(handle, { key: 'Home' })
  expect(handle).toHaveAttribute('aria-valuenow', '220')
})

it('keeps the list width preference while hiding desktop resize controls on phones', () => {
  display.phone = true
  render(wrap(pane()))
  expect(screen.queryByRole('separator')).toBeNull()
  expect(screen.getByText('Editor content')).toBeVisible()
  expect(screen.getByText('Document list').closest('aside')).toHaveAttribute('inert')
})

it('keeps the current editor mounted while visiting its list on narrow screens', () => {
  display.phone = true
  render(wrap(<WorkPane label="Documents" listHref="/s/me/doc" detailSelected open onOpenChange={vi.fn()} panel={<p>Document list</p>} head={<h1>Page title</h1>}
    listAction={<button>New page</button>} action={<button>Save page</button>}><input aria-label="Draft" defaultValue="Unsaved draft" /></WorkPane>))
  const editor = screen.getByRole('textbox', { name: 'Draft' })
  expect(screen.getByRole('heading', { name: 'Page title' }).closest('.wb-main-head')).toHaveAttribute('data-variant', 'workspace')
  expect(document.body).toHaveFocus()
  expect(screen.queryByRole('button', { name: 'New page' })).toBeNull()
  expect(screen.getByRole('button', { name: 'Save page' })).toBeVisible()
  fireEvent.click(screen.getByRole('button', { name: 'Back to Documents' }))
  expect(editor.closest('.wb-view')).toHaveAttribute('inert')
  expect(screen.getByRole('complementary', { name: 'Documents' })).toHaveFocus()
  const directoryTitle = screen.getByRole('heading', { name: 'Documents' })
  expect(directoryTitle).toBeVisible()
  expect(directoryTitle.closest('.wb-main-head')).toHaveAttribute('data-variant', 'page')
  expect(screen.getByRole('button', { name: 'New page' })).toBeVisible()
  expect(screen.queryByRole('button', { name: 'Save page' })).toBeNull()
  expect(editor).toHaveValue('Unsaved draft')
  fireEvent.click(screen.getByRole('button', { name: 'Back to content' }))
  expect(screen.getByRole('textbox', { name: 'Draft' })).toBe(editor)
  expect(editor.closest('.wb-view')).not.toHaveAttribute('inert')
  expect(editor.closest('.wb-view')).toHaveFocus()
})

it('provides an explicit clear action and consumes Escape only when search text exists', () => {
  const changed = vi.fn()
  const view = render(wrap(<PanelSearch value="draft" onChange={changed} placeholder="Find documents" icon={<span />} />))
  fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Escape' })
  expect(changed).toHaveBeenLastCalledWith('')
  screen.getByRole('button', { name: 'Clear' }).focus()
  fireEvent.click(screen.getByRole('button', { name: 'Clear' }))
  expect(changed).toHaveBeenCalledTimes(2)
  expect(screen.getByRole('textbox')).toHaveFocus()
  view.rerender(wrap(<PanelSearch value="" onChange={changed} placeholder="Find documents" icon={<span />} />))
  expect(screen.queryByRole('button', { name: 'Clear' })).toBeNull()
})

it('lets Escape cancel IME composition without clearing the query or closing the parent', () => {
  const changed = vi.fn()
  const parentKey = vi.fn()
  render(wrap(<PanelSearch value="草稿" onChange={changed} placeholder="Find documents" icon={<span />} />))
  document.addEventListener('keydown', parentKey)
  fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Escape', isComposing: true })
  document.removeEventListener('keydown', parentKey)
  expect(changed).not.toHaveBeenCalled()
  expect(parentKey).not.toHaveBeenCalled()
})

it('retains the preferred panel width when the content budget temporarily narrows', () => {
  function SizedPane({ available }: { available: number }) {
    const resize = usePanelResize({ storageKey: 'width-test', availableWidth: available, initialWidth: 320 })
    return <PanelResize resize={resize} label="Directory" />
  }
  const view = render(wrap(<SizedPane available={1200} />))
  const handle = screen.getByRole('separator')
  fireEvent.keyDown(handle, { key: 'ArrowRight' })
  expect(handle).toHaveAttribute('aria-valuenow', '336')
  view.rerender(wrap(<SizedPane available={780} />))
  expect(handle).toHaveAttribute('aria-valuenow', '292')
  expect(localStorage.getItem('width-test')).toBe('336')
  view.rerender(wrap(<SizedPane available={1200} />))
  expect(handle).toHaveAttribute('aria-valuenow', '336')
  fireEvent.doubleClick(handle)
  expect(handle).toHaveAttribute('aria-valuenow', '320')
})

it('uses the same keyboard separator contract for a right-hand panel', () => {
  function RightPane() {
    const resize = usePanelResize({ storageKey: 'right-test', availableWidth: 1200, side: 'right' })
    return <PanelResize resize={resize} label="Properties" />
  }
  render(wrap(<RightPane />))
  const handle = screen.getByRole('separator')
  fireEvent.keyDown(handle, { key: 'ArrowLeft' })
  expect(handle).toHaveAttribute('aria-valuenow', '296')
  fireEvent.keyDown(handle, { key: 'ArrowRight' })
  expect(handle).toHaveAttribute('aria-valuenow', '280')
})

it('uses one full-width directory at the index, with no duplicate detail view', () => {
  render(wrap(<WorkPane directoryIndex detailSelected={false} label="Documents" listHref="/s/me/doc" open onOpenChange={vi.fn()}
    panel={<span>Document list</span>} head={<h1>Documents</h1>} listAction={<button>New page</button>}>
    <p>Editor content</p>
  </WorkPane>))
  expect(screen.getByRole('complementary', { name: 'Documents' })).toHaveTextContent('Document list')
  expect(screen.getByRole('heading', { name: 'Documents' }).closest('.wb-main-head')).toHaveAttribute('data-variant', 'page')
  expect(screen.getAllByRole('button', { name: 'New page' })).toHaveLength(1)
  expect(screen.queryByText('Editor content')).toBeNull()
  expect(screen.queryByRole('separator')).toBeNull()
})
