import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import type { ChannelRun } from '@console/types'
import { RunInspector } from './IntegrationInspectors'

vi.mock('../../state/space', () => ({ useSpace: () => ({ homeKey: '', personal: true }) }))

function inspect(run: ChannelRun) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  vi.spyOn(api, 'channelRun').mockResolvedValue({ run })
  render(<I18nProvider><QueryClientProvider client={client}><MemoryRouter>
    <RunInspector id={run.id} onClose={() => {}} />
  </MemoryRouter></QueryClientProvider></I18nProvider>)
}

const run: ChannelRun = {
  id: 'turn', kind: 'workbench', name: 'Operators', status: 'completed', deliveryStatus: 'failed',
  eventId: 'in', createdAt: '2026-12-05T05:00:00Z', turnId: 'turn',
  input: 'Report to the operators.', output: 'Report generated.',
  channelTools: [{ name: 'channel_send', description: 'Authorised:\n- "Original label" (channelId "old", up to 20480 UTF-8 bytes)', parameters: {} }],
  toolCalls: [{ id: 'call', name: 'channel_send', conversationId: 'chat', status: 'failed', errorCode: 'delivery_rejected',
    result: '{"error":"The bot was removed from the chat."}', arguments: '{"channelId":"old","content":"Here is the report."}',
    createdAt: '2026-12-05T05:00:01Z', version: 1 }],
}

it('separates delivery from the Agent result and reads the historical name and original rejection', async () => {
  inspect(run)
  const panel = within(await screen.findByRole('article', { name: 'Operators' }))
  expect(await panel.findByText('Report generated.')).toBeVisible()
  expect(panel.getByText('Report to the operators.')).toBeVisible()
  expect(panel.getAllByRole('heading', { level: 2 }).map((heading) => heading.textContent)).toEqual([
    'Agent answer', 'Delivery attempts', 'Agent input',
  ])
  expect(panel.getByText('Completed')).toBeVisible()
  expect(panel.getByText('Original label', { selector: '.integration-call span' })).toBeVisible()
  expect(panel.getByText('The bot was removed from the chat.')).toBeVisible()
  expect(panel.queryByRole('button', { name: 'Retry delivery' })).toBeNull()
})

it('keeps a successful retry separate from the original error and uses structured destination names', async () => {
  inspect({ ...run, deliveryStatus: 'sent', channelTools: [{ name: 'channel_send', description: '', parameters: {}, destinationNames: { old: 'Frozen room' } }],
    deliveryRetries: [{ toolCallId: 'call', status: 'sent', createdAt: '2026-12-05T05:01:00Z' }] })
  expect(await screen.findByText('Frozen room')).toBeVisible()
  expect(screen.getByText('Sent')).toBeVisible()
  expect(screen.getByText('The bot was removed from the chat.')).toBeVisible()
  expect(screen.getByText('Retry · Sent')).toBeVisible()
})

it('labels a skipped sample without reporting that prepared text actually went to the Agent', async () => {
  inspect({ ...run, turnId: undefined, status: 'skipped', test: true, output: undefined, toolCalls: undefined, channelTools: undefined })
  expect(await screen.findByText('Prepared input')).toBeVisible()
  expect(screen.getByText('Test run')).toBeVisible()
  expect(screen.getByText('External delivery skipped')).toBeVisible()
  expect(screen.queryByRole('heading', { name: 'Delivery attempts' })).toBeNull()
})
