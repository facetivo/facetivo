import { fireEvent, render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { DashboardView, DocumentView } from './Documents'

vi.mock('@console/i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
it('HTML tool previews render only static sanitized documents without script-enabled iframes', () => {
  const onOpen = vi.fn()
  const { container } = render(<DocumentView result={{ document: { title: 'Preview', format: 'html', documentId: 'doc',
    body: '<h1>Body</h1><script>window.pwned = true</script><img src="javascript:alert(1)" onerror="alert(1)"><iframe src="/api/private"></iframe>' } }} onOpen={onOpen} />)
  expect(screen.getByRole('heading', { name: 'Body' })).toBeVisible()
  expect(container.querySelector('script, iframe')).toBeNull()
  expect(container.querySelector('[onerror]')).toBeNull()
  expect(container.querySelector('img')?.getAttribute('src')).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: 'workbench.openAsPage' }))
  expect(onOpen).toHaveBeenCalledExactlyOnceWith('doc')
})

it('keeps excerpts as source text even when they contain HTML or partial Markdown', () => {
  const body = '<h1>Only a fragment</h1><script>missing suffix'
  const { container, rerender } = render(<DocumentView result={{ title: 'Search', format: 'html', partial: true, body }} />)
  expect(screen.getByText('tools.excerpt')).toBeVisible()
  expect(container.querySelector('pre')?.textContent).toBe(body)
  expect(container.querySelector('h1, script')).toBeNull()
  rerender(<DocumentView result={{ title: 'Search', format: 'markdown', partial: true, body: '# Half' }} />)
  expect(container.querySelector('pre')?.textContent).toBe('# Half')
  expect(container.querySelector('h1')).toBeNull()
})

it('displays the requested dashboard index and section references', () => {
  const onOpen = vi.fn()
  const result = { name: 'Regions', dashboardId: 'dash', partial: true, groupId: null }
  const { rerender } = render(<DashboardView onOpen={onOpen} result={{ ...result, panelIndex: [{ id: 'a', title: 'South' }] }} />)
  expect(screen.getByText('South')).toBeVisible()
  expect(screen.getByText('tools.selectedContent')).toBeVisible()
  fireEvent.click(screen.getByRole('button', { name: 'artifacts.openDashboard' }))
  expect(onOpen).toHaveBeenCalledExactlyOnceWith('dash', null)
  rerender(<DashboardView result={{ ...result, sections: [{ id: 'x', title: 'Sites' }] }} />)
  expect(screen.getByText('Sites')).toBeVisible()
})
