import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import { beforeEach, expect, it, vi } from 'vitest'
import { PresetsPage } from './PresetsPage'
import { workbenchApi as api } from '@console/lib/api'
import '../../components/content/Markdown'

vi.mock('@console/i18n', () => ({ useI18n: () => ({ t: (key: string) => key, errorText: (error: Error) => error.message }) }))
vi.mock('../../state/space', () => ({ useSpace: () => ({ personal: true, key: 'me', href: (path: string) => `/s/me${path}` }) }))
vi.mock('../shell/Pane', async (original) => ({ ...await original<typeof import('../shell/Pane')>(),
  WorkPane: ({ panel, children }: { panel: React.ReactNode; children: React.ReactNode }) => <main>{panel}{children}</main>,
  usePaneOpen: () => [true, vi.fn()],
  useHeadSlot: () => ({ node: null, ref: vi.fn() }),
}))
const preset = { id: 'preset', key: 'guide', kind: 'guideline' as const, title: 'Guide', body: 'Original text', enabled: true, ownerId: 'reader', version: 1, createdAt: '', updatedAt: '' }

beforeEach(() => {
  vi.spyOn(api, 'namedPreset').mockResolvedValue({ preset })
  vi.spyOn(api, 'listPresets').mockImplementation(async ({ q } = {}) => ({ items: q ? [] : [preset], total: q ? 0 : 1, page: 1, pageSize: 20 }))
})

it('preserves the raw draft and unsaved state when switching between Markdown preview and editing', async () => {
  const update = vi.spyOn(api, 'updatePreset')
  const router = createMemoryRouter([{ path: '/s/me/presets/:key', element: <PresetsPage /> }], { initialEntries: ['/s/me/presets/guide'] })
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><RouterProvider router={router} /></QueryClientProvider>)
  const body = await screen.findByRole('textbox', { name: 'presets.body' })
  const draft = '# Draft preview\n\n**Keep formatting**\n\n  Unsaved text  '
  fireEvent.change(body, { target: { value: draft } })
  fireEvent.click(screen.getByRole('tab', { name: 'docs.viewPreview' }))
  expect(await screen.findByRole('heading', { name: 'Draft preview' })).toBeVisible()
  expect(screen.getByText('Keep formatting').tagName).toBe('STRONG')
  expect(screen.getByRole('button', { name: 'common.save' })).toBeEnabled()
  expect(screen.getByText('agents.unsaved')).toBeVisible()
  fireEvent.keyDown(screen.getByRole('tab', { name: 'docs.viewPreview' }), { key: 'ArrowLeft' })
  expect(screen.getByRole('tab', { name: 'common.edit' })).toHaveFocus()
  expect(screen.getByRole('textbox', { name: 'presets.body' })).toHaveValue(draft)
  expect(update).not.toHaveBeenCalled()
  update.mockResolvedValue({ preset: { ...preset, body: draft, version: 2 } })
  fireEvent.click(screen.getByRole('tab', { name: 'docs.viewPreview' }))
  fireEvent.click(screen.getByRole('button', { name: 'common.save' }))
  await waitFor(() => expect(update).toHaveBeenCalledWith('preset', expect.objectContaining({ body: draft, expectedVersion: 1 })))
})

it('editing survives independent list search and saves preserve edits made after the request snapshot', async () => {
  let done!: (value: { preset: typeof preset }) => void
  vi.spyOn(api, 'updatePreset').mockImplementation(() => new Promise((resolve) => { done = resolve }))
  const router = createMemoryRouter([{ path: '/s/me/presets/:key', element: <PresetsPage /> }], { initialEntries: ['/s/me/presets/guide'] })
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><RouterProvider router={router} /></QueryClientProvider>)
  const body = await screen.findByRole('textbox', { name: 'presets.body' })
  fireEvent.change(body, { target: { value: 'Unsaved text' } })
  fireEvent.change(screen.getByRole('textbox', { name: 'presets.search' }), { target: { value: 'Other' } })
  await waitFor(() => expect(api.listPresets).toHaveBeenLastCalledWith(expect.objectContaining({ q: 'Other' })))
  expect(body).toHaveValue('Unsaved text')
  fireEvent.click(screen.getByRole('button', { name: 'common.save' }))
  await waitFor(() => expect(api.updatePreset).toHaveBeenCalledTimes(1))
  fireEvent.change(body, { target: { value: 'Newer text' } })
  done({ preset: { ...preset, body: 'Unsaved text', version: 2 } })
  await waitFor(() => expect(screen.getByRole('button', { name: 'common.save' })).toBeEnabled())
  expect(body).toHaveValue('Newer text')
})
