import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider, useQueryClient } from '@tanstack/react-query'
import { expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
const draws = vi.hoisted(() => vi.fn())
vi.mock('../documents/DocumentEditor', () => ({ default: function DocumentProbe({ id }: { id: string }) {
  const page = useQueryClient().getQueryData<{ document: { body: string } }>(['document', id])
  draws(page?.document.body)
  return <p>{page?.document.body}</p>
} }))
import ArtifactBody from './ArtifactBody'

it('artifact identity and body use ID-based reads beyond the first catalog page without rendering cached drafts from an old account', async () => {
  vi.spyOn(api, 'getDocument').mockResolvedValue({ document: { id: 'doc', groupId: 'home', body: 'Current account body' } } as Awaited<ReturnType<typeof api.getDocument>>)
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  client.setQueryData(['document', 'doc'], { document: { id: 'doc', body: 'Old account private draft' } })
  render(<QueryClientProvider client={client}><I18nProvider><ArtifactBody documentId="doc" scope="new:home" homeKey="home" /></I18nProvider></QueryClientProvider>)
  expect(screen.queryByText('Old account private draft')).toBeNull()
  expect(await screen.findByText('Current account body')).toBeVisible()
  expect(draws.mock.calls.every(([body]) => body === 'Current account body')).toBe(true)
})

it('readable documents outside the current home do not appear in the artifact editor', async () => {
  vi.spyOn(api, 'getDocument').mockResolvedValue({ document: { id: 'doc', groupId: 'other', body: 'Other space body' } } as Awaited<ReturnType<typeof api.getDocument>>)
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={client}><I18nProvider><ArtifactBody documentId="doc" scope="account:home" homeKey="home" /></I18nProvider></QueryClientProvider>)
  await screen.findByRole('alert')
  expect(draws).not.toHaveBeenCalled()
})
