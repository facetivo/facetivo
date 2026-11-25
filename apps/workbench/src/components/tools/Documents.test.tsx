import { fireEvent, render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { DocumentView } from './Documents'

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
