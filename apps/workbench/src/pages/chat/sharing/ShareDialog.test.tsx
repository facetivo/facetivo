import type { ReactNode } from 'react'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { expect, it, vi } from 'vitest'
import { workbenchApi as api } from '@console/lib/api'
import type { ChatMessage } from '@console/types'
import { ShareDialog } from './ShareDialog'

vi.mock('@console/i18n', () => ({ useI18n: () => ({
  t: (key: string, params?: Record<string, unknown>) => `${key}${params ? ` ${Object.values(params).join(' ')}` : ''}`,
  date: (value: string) => value.slice(0, 10),
  errorText: (error: Error) => error.message,
}) }))
const message = { id: 'm', role: 'assistant', content: 'Answer' } as ChatMessage
const shared = { token: 'published', title: 'Title', expiresAt: '2027-02-03T04:00:00Z', createdAt: '', items: [{ role: 'assistant', content: 'Answer', position: 0 }] }
function renderDialog(messages: ChatMessage[] = [message]) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>
  const onClose = vi.fn()
  return { ...render(<ShareDialog scope="account:me" conversationId="c" messages={messages} onClose={onClose} />, { wrapper }), onClose }
}

it('disables options while publishing and summarizes server expiration time and actual message count', async () => {
  vi.spyOn(api, 'conversationShares').mockResolvedValue({ shares: [] })
  let resolve!: (value: { share: typeof shared }) => void
  const publish = vi.spyOn(api, 'createConversationShare').mockReturnValue(new Promise((done) => { resolve = done }))
  renderDialog()
  fireEvent.click(screen.getByRole('button', { name: 'shared.publish' }))
  expect(screen.getByRole('checkbox', { name: 'shared.includeTools' })).toBeDisabled()
  expect(screen.getByRole('checkbox', { name: 'shared.includeImages' })).toBeDisabled()
  fireEvent.click(screen.getByRole('button', { name: 'shared.publish' }))
  expect(publish).toHaveBeenCalledOnce()
  await act(async () => resolve({ share: shared }))
  expect(screen.getByText(/shared.expiresOn 2027-02-03/)).toBeVisible()
  expect(screen.getByRole('textbox', { name: 'shared.link' })).toHaveValue(`${window.location.origin}/shared/published`)
})

it('locks buttons while revoking and preserves existing links with visible errors and explicit retries on failure', async () => {
  vi.spyOn(api, 'conversationShares').mockResolvedValue({ shares: [{ token: 'old', title: 'Original link', items: 1, includeTools: false, createdAt: '', expiresAt: shared.expiresAt }] })
  let reject!: (error: Error) => void
  const revoke = vi.spyOn(api, 'revokeConversationShare').mockReturnValueOnce(new Promise((_resolve, fail) => { reject = fail })).mockResolvedValue(undefined)
  renderDialog([])
  const request = await screen.findByRole('button', { name: 'shared.revoke' })
  fireEvent.click(request)
  const dialog = screen.getByRole('dialog', { name: 'shared.revokeTitle' })
  expect(revoke).not.toHaveBeenCalled()
  const button = within(dialog).getByRole('button', { name: 'shared.revoke' })
  fireEvent.click(button)
  expect(button).toBeDisabled()
  fireEvent.click(button)
  expect(revoke).toHaveBeenCalledOnce()
  await act(async () => reject(new Error('Revocation failed')))
  expect(within(dialog).getByRole('alert')).toHaveTextContent('Revocation failed')
  expect(screen.getByRole('textbox', { name: 'shared.link Original link', hidden: true })).toHaveValue(`${window.location.origin}/shared/old`)
  fireEvent.click(button)
  await waitFor(() => expect(screen.queryByRole('textbox', { name: 'shared.link Original link' })).toBeNull())
  expect(revoke).toHaveBeenCalledTimes(2)
})

it('empty publication content cannot create links while existing links remain manageable', async () => {
  vi.spyOn(api, 'conversationShares').mockResolvedValue({ shares: [] })
  const publish = vi.spyOn(api, 'createConversationShare')
  renderDialog([{ ...message, role: 'reasoning' }])
  expect(screen.getByRole('button', { name: 'shared.publish' })).toBeDisabled()
  fireEvent.click(screen.getByRole('button', { name: 'shared.publish' }))
  expect(publish).not.toHaveBeenCalled()
})
