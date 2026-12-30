import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import { beforeEach, expect, it, vi } from 'vitest'
import { HandbookPage, LegacyPresetRoute } from './HandbookPage'
import { workbenchApi as api } from '@console/lib/api'
import type { Brief } from '@console/types'
import '../../components/content/Markdown'

vi.mock('@console/i18n', () => ({ useI18n: () => ({ t: (key: string) => key, errorText: (error: Error) => error.message, fieldText: () => ({}) }) }))
vi.mock('@console/state/auth', () => ({ useAuth: () => ({ user: { id: 'reader' } }) }))
vi.mock('@console/state/toast', () => ({ useToast: () => ({ push: vi.fn() }) }))
vi.mock('../../state/space', () => ({ useSpace: () => ({ personal: true, key: 'me', homeKey: '', canEdit: true, canManage: false, href: (path: string) => `/s/me${path}` }) }))
vi.mock('../shell/Pane', async (original) => ({ ...await original<typeof import('../shell/Pane')>(),
  WorkPane: ({ panel, head, children }: { panel: React.ReactNode; head: React.ReactNode; children: React.ReactNode }) => <main>{head}{panel}{children}</main>,
  usePaneOpen: () => [true, vi.fn()],
  useHeadSlot: () => ({ node: null, ref: vi.fn() }),
}))
const preset = { id: 'preset', key: 'guide', kind: 'guideline' as const, title: 'Guide', body: 'Original text', enabled: true, ownerId: 'reader', version: 1, createdAt: '', updatedAt: '' }
const brief: Brief = { id: 'brief', ownerId: 'reader', title: 'November channels', body: 'Facts about November', source: '', applicability: '', published: true, version: 1, createdAt: '', updatedAt: '' }

beforeEach(() => {
  vi.spyOn(api, 'namedPreset').mockResolvedValue({ preset })
  vi.spyOn(api, 'getPreset').mockResolvedValue({ preset })
  vi.spyOn(api, 'listPresets').mockImplementation(async ({ q, kind } = {}) => {
    const items = q || kind !== 'guideline' ? [] : [preset]
    return { items, total: items.length, page: 1, pageSize: 30 }
  })
  vi.spyOn(api, 'listBriefs').mockResolvedValue({ items: [brief], total: 1, page: 1, pageSize: 30 })
  vi.spyOn(api, 'brief').mockResolvedValue({ brief })
})

function mount(path = '/s/me/handbook/preset?tab=guidelines&edit=1') {
  const router = createMemoryRouter([
    { path: '/s/me/handbook/:id?', element: <HandbookPage /> },
    { path: '/s/me/presets/:key', element: <LegacyPresetRoute /> },
  ], { initialEntries: [path] })
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><RouterProvider router={router} /></QueryClientProvider>)
  return router
}

it('preserves the raw draft and unsaved state when switching between Markdown preview and editing', async () => {
  const update = vi.spyOn(api, 'updatePreset')
  mount()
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
  mount()
  const body = await screen.findByRole('textbox', { name: 'presets.body' })
  fireEvent.change(body, { target: { value: 'Unsaved text' } })
  fireEvent.change(screen.getByRole('textbox', { name: 'handbook.search' }), { target: { value: 'Other' } })
  await waitFor(() => expect(api.listPresets).toHaveBeenLastCalledWith(expect.objectContaining({ q: 'Other' })))
  expect(body).toHaveValue('Unsaved text')
  fireEvent.click(screen.getByRole('button', { name: 'common.save' }))
  await waitFor(() => expect(api.updatePreset).toHaveBeenCalledTimes(1))
  fireEvent.change(body, { target: { value: 'Newer text' } })
  done({ preset: { ...preset, body: 'Unsaved text', version: 2 } })
  await waitFor(() => expect(screen.getByRole('button', { name: 'common.save' })).toBeEnabled())
  expect(body).toHaveValue('Newer text')
})

it('keeps three separate directories and opens existing entries in reading mode', async () => {
  const router = mount('/s/me/handbook')
  expect(await screen.findByRole('link', { name: brief.title })).toBeVisible()
  expect(api.listPresets).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('tab', { name: 'handbook.playbooks' }))
  expect(await screen.findByText('handbook.emptyPlaybooks')).toBeVisible()
  expect(api.listPresets).toHaveBeenCalledWith(expect.objectContaining({ kind: 'playbook' }))
  expect(screen.queryByRole('button', { name: 'handbook.importCSV' })).toBeNull()
  fireEvent.click(screen.getByRole('tab', { name: 'handbook.guidelines' }))
  fireEvent.click(await screen.findByRole('link', { name: preset.title }))
  expect(await screen.findByText(preset.body)).toBeVisible()
  expect(router.state.location.search).toBe('?tab=guidelines')
  expect(screen.queryByRole('textbox', { name: 'presets.body' })).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: 'common.edit' }))
  expect(await screen.findByRole('textbox', { name: 'presets.body' })).toHaveValue(preset.body)
})

it('clears only the directory search and keeps the selected tab and unsaved editor draft', async () => {
  const router = mount('/s/me/handbook/preset?tab=guidelines&edit=1&q=Other')
  const editor = await screen.findByRole('textbox', { name: 'presets.body' })
  fireEvent.change(editor, { target: { value: 'Unsaved text' } })
  const reset = await screen.findByRole('button', { name: 'workbench.clearSearch' })
  fireEvent.click(reset)
  expect(await screen.findByRole('link', { name: 'Guide' })).toHaveAttribute('aria-current', 'page')
  expect(screen.getByRole('textbox', { name: 'handbook.search' })).toHaveFocus()
  expect(router.state.location.search).toBe('?tab=guidelines&edit=1')
  expect(editor).toHaveValue('Unsaved text')
})

it('redirects old preset shortcuts to their type and stays in reading mode', async () => {
  const router = mount('/s/me/presets/guide')
  expect(await screen.findByText(preset.body)).toBeVisible()
  expect(router.state.location).toMatchObject({ pathname: '/s/me/handbook/preset', search: '?tab=guidelines' })
})

it('can save one brief and immediately enter another', async () => {
  vi.spyOn(api, 'createBrief').mockResolvedValue({ brief: { ...brief, published: false } })
  const router = mount('/s/me/handbook?tab=briefs')
  fireEvent.click(screen.getByRole('button', { name: 'handbook.newBrief' }))
  const title = await screen.findByRole('textbox', { name: 'presets.name' })
  fireEvent.change(title, { target: { value: brief.title } })
  fireEvent.change(screen.getByRole('textbox', { name: 'presets.body' }), { target: { value: brief.body } })
  fireEvent.click(screen.getByRole('switch', { name: 'handbook.publish' }))
  fireEvent.click(screen.getByRole('button', { name: 'handbook.saveAndContinue' }))
  await waitFor(() => expect(screen.getByRole('textbox', { name: 'presets.name' })).toHaveValue(''))
  expect(screen.getByRole('textbox', { name: 'presets.name' })).toHaveFocus()
  expect(screen.getByRole('switch', { name: 'handbook.publish' })).toHaveAttribute('aria-checked', 'false')
  expect(router.state.location.search).toBe('?tab=briefs&create=1')
  expect(api.createBrief).toHaveBeenCalledWith(expect.objectContaining({ title: brief.title, body: brief.body, published: false }))
})
