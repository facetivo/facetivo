import type { ReactNode } from 'react'
import { act, fireEvent, render, renderHook, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryRouter, MemoryRouter, RouterProvider } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { workbenchApi as api } from '@console/lib/api'
import type { Document, DocumentDraft } from '@console/types'
import DocumentEditor from './DocumentEditor'
import { allow, allowedBy, declineBody, declinedBody } from './runConsent'
import { useDocumentTrust, type Trust } from '../../state/documentTrust'
import DocumentsPanel from './DocumentsPanel'

vi.mock('@console/i18n', () => ({ useI18n: () => ({
  t: (key: string) => key, relative: () => '', dateTime: () => '',
  errorText: (error: unknown) => error instanceof Error ? error.message : String(error),
}) }))
vi.mock('@console/state/toast', () => ({ useToast: () => ({ push: vi.fn() }) }))
vi.mock('@console/state/auth', () => ({ useAuth: () => ({ user: { id: 'account-a' } }) }))
vi.mock('@console/state/theme', () => ({ useTheme: () => ({ choice: 'light' }) }))
vi.mock('../../state/space', () => ({ useSpaceOrNull: () => null }))
vi.mock('../content/Markdown', () => ({ default: ({ text }: { text: string }) => <div>{text}</div> }))
vi.mock('./HtmlPane', () => ({ default: ({ running, text }: { running: boolean; text: string }) =>
  <div data-html-source={text}>{running ? 'Running' : 'Static'}</div>,
}))
vi.mock('./SourceEditor', () => ({ default: ({ value, onChange, label }: { value: string; onChange: (value: string) => void; label: string }) =>
  <textarea aria-label={label} value={value} onChange={(event) => onChange(event.target.value)} />,
}))

const published: Document = {
  id: 'doc', ownerId: 'account-a', groupId: null, parentId: null, position: 0,
  title: 'Published', slug: 'published', format: 'markdown', visibility: 'private',
  body: 'published body', bodySha256: 'published-hash', version: 1, canEdit: true, published: true,
  createdAt: '2026-01-01T00:00:00Z', updatedAt: '2026-01-01T00:00:00Z',
}
const draftOf = (body: string, seq = 1): DocumentDraft => ({
  documentId: 'doc', ownerId: 'account-a', title: 'Published', body,
  bodySha256: `hash-${body}`, seq, baseVersion: 1, needsReview: false, updatedAt: '2026-01-02T00:00:00Z',
})
function deferred<T>() {
  let resolve!: (result: T) => void
  let reject!: (reason: unknown) => void
  const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no })
  return { promise, resolve, reject }
}
function pageAction(key: string) {
  fireEvent.click(screen.getByRole('button', { name: 'docs.documentMenu' }))
  fireEvent.click(screen.getByRole('menuitem', { name: key }))
}
async function openEditor(panel?: ReactNode, variant: 'page' | 'panel' = 'page') {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity }, mutations: { retry: false } } })
  const router = createMemoryRouter([
    { path: '/doc', element: <>{panel}<DocumentEditor id="doc" variant={variant} onSaved={() => {}} /></> },
    { path: '/away', element: <p>Away</p> },
  ], { initialEntries: ['/doc'] })
  const view = render(<QueryClientProvider client={client}><RouterProvider router={router} /></QueryClientProvider>)
  await waitFor(() => expect(screen.queryByRole('button', { name: /^docs\.(modeEdit|reviewDraft)$/ }) || screen.queryByRole('textbox', { name: /^docs\.bodyLabel/ })).toBeInTheDocument())
  const enter = screen.queryByRole('button', { name: /^docs\.(modeEdit|reviewDraft)$/ })
  if (enter) fireEvent.click(enter)
  const editor = await screen.findByRole('textbox', { name: /^docs\.bodyLabel/ })
  return { client, router, editor, ...view }
}

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  vi.stubGlobal('IntersectionObserver', class { observe() {} disconnect() {} })
  vi.spyOn(api, 'getDocument').mockResolvedValue({ document: published, draft: null })
  vi.spyOn(api, 'documentTrusts').mockResolvedValue({ items: [] })
})
afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals() })

it('leaves panel expansion to the artifact frame and retains source and preview switching', async () => {
  const { editor } = await openEditor(undefined, 'panel')
  expect(screen.queryByRole('button', { name: 'docs.previewFull' })).toBeNull()
  expect(screen.queryByRole('button', { name: 'docs.previewRestore' })).toBeNull()
  fireEvent.change(editor, { target: { value: 'Keep panel draft' } })
  fireEvent.click(screen.getByRole('button', { name: 'docs.viewPreview' }))
  expect(editor.closest('.wb-document-source')).toHaveAttribute('hidden')
  expect(screen.queryByRole('button', { name: 'docs.previewRestore' })).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: 'docs.viewSource' }))
  expect(screen.getByRole('textbox', { name: 'docs.bodyLabel' })).toBe(editor)
  expect(editor).toHaveValue('Keep panel draft')
  expect(editor.closest('.wb-document-source')).not.toHaveAttribute('hidden')
})

it('previews published document history and restores after confirmation', async () => {
  const first = { version: 1, title: 'First draft', createdAt: published.createdAt }
  const second = { version: 2, title: 'Published', createdAt: published.updatedAt }
  const current = { ...published, version: 3 }
  const restored = { ...published, version: 4, title: first.title, body: 'Earlier body' }
  vi.spyOn(api, 'getDocument').mockResolvedValue({ document: current, draft: null })
  vi.spyOn(api, 'documentVersions').mockResolvedValue({ items: [second, first], currentVersion: 3 })
  vi.spyOn(api, 'documentVersion').mockImplementation(async (_id, revision) => ({
    version: revision === 1 ? { ...first, body: restored.body, format: 'markdown' } : { ...second, body: current.body, format: 'markdown' },
  }))
  const restore = vi.spyOn(api, 'restoreDocumentVersion').mockImplementation(async () => {
    vi.spyOn(api, 'getDocument').mockResolvedValue({ document: restored, draft: null })
    return { document: restored }
  })
  await openEditor()
  pageAction('history.title')
  const history = within(screen.getByRole('dialog', { name: 'history.title' }))
  const latest = await history.findByRole('button', { name: /history.current/ })
  expect(latest).toHaveAttribute('aria-pressed', 'true')
  expect(history.getByRole('button', { name: 'history.restore' })).toBeDisabled()
  fireEvent.click(history.getByRole('button', { name: /First draft/ }))
  expect(await history.findByText(restored.body)).toBeVisible()
  fireEvent.click(history.getByRole('button', { name: 'history.restore' }))
  expect(history.getByText('history.confirmHint')).toBeVisible()
  expect(restore).not.toHaveBeenCalled()
  fireEvent.click(history.getByRole('button', { name: 'history.restore' }))
  await waitFor(() => expect(restore).toHaveBeenCalledExactlyOnceWith('doc', 1, 3))
  expect(await screen.findByRole('heading', { name: first.title })).toBeVisible()
  expect(screen.queryByRole('dialog', { name: 'history.title' })).toBeNull()
})

it('runs only the selected historical HTML with a fresh opt-in after leaving its preview', async () => {
  const first = { version: 1, title: 'First HTML', createdAt: published.createdAt, format: 'html' as const,
    body: '<p>First report</p><script>document.body.dataset.report = "first"</script>' }
  const second = { version: 2, title: 'Second HTML', createdAt: published.createdAt, format: 'html' as const,
    body: '<style>p { color: red }</style><p>Second report</p>' }
  const newest = { version: 3, title: published.title, createdAt: published.updatedAt, format: published.format, body: published.body }
  const versions = [newest, second, first]
  vi.spyOn(api, 'getDocument').mockResolvedValue({ document: { ...published, version: 3 }, draft: null })
  vi.spyOn(api, 'documentVersions').mockResolvedValue({ items: versions.map(({ body: _body, ...version }) => version), currentVersion: 3 })
  vi.spyOn(api, 'documentVersion').mockImplementation(async (_id, revision) => ({ version: versions.find((version) => version.version === revision)! }))
  const setTrust = vi.spyOn(api, 'setDocumentTrust')
  allow('account-a', 'doc', published.bodySha256)
  await openEditor()

  pageAction('history.title')
  let history = within(screen.getByRole('dialog', { name: 'history.title' }))
  expect(await history.findByText(newest.body)).toBeVisible()
  expect(history.queryByRole('button', { name: 'history.runHtml' })).toBeNull()
  fireEvent.click(history.getByRole('button', { name: /First HTML/ }))
  expect(await history.findByText('Static')).toHaveAttribute('data-html-source', first.body)
  expect(history.queryByText('Running')).toBeNull()
  fireEvent.click(history.getByRole('button', { name: 'history.runHtml' }))
  expect(history.getByText('Running')).toHaveAttribute('data-html-source', first.body)

  fireEvent.click(history.getByRole('button', { name: 'history.source' }))
  expect(history.getByText(first.body)).toBeVisible()
  expect(history.queryByText('Running')).toBeNull()
  fireEvent.click(history.getByRole('button', { name: 'history.preview' }))
  expect(await history.findByText('Static')).toBeVisible()
  fireEvent.click(history.getByRole('button', { name: 'history.runHtml' }))
  expect(history.getByText('Running')).toBeVisible()

  fireEvent.click(history.getByRole('button', { name: /Second HTML/ }))
  expect(await history.findByText('Static')).toHaveAttribute('data-html-source', second.body)
  expect(history.queryByText('Running')).toBeNull()
  fireEvent.click(history.getByRole('button', { name: /First HTML/ }))
  expect(await history.findByText('Static')).toHaveAttribute('data-html-source', first.body)
  fireEvent.click(history.getByRole('button', { name: 'history.runHtml' }))
  fireEvent.click(history.getAllByRole('button', { name: 'common.close' })[0])

  pageAction('history.title')
  history = within(screen.getByRole('dialog', { name: 'history.title' }))
  fireEvent.click(await history.findByRole('button', { name: /First HTML/ }))
  expect(await history.findByText('Static')).toBeVisible()
  expect(history.queryByText('Running')).toBeNull()
  expect(allowedBy('account-a', 'doc')).toEqual([published.bodySha256])
  expect(setTrust).not.toHaveBeenCalled()
})

it('shows document history with a draft and leaves its unsaved text in place', async () => {
  const historical = { version: 1, title: 'Older page', createdAt: published.createdAt }
  const newest = { version: 2, title: 'Published', createdAt: published.updatedAt }
  vi.spyOn(api, 'getDocument').mockResolvedValue({ document: { ...published, version: 2 }, draft: null })
  vi.spyOn(api, 'documentVersions').mockResolvedValue({ items: [newest, historical], currentVersion: 2 })
  vi.spyOn(api, 'documentVersion').mockImplementation(async (_id, revision) => ({
    version: { ...(revision === 1 ? historical : newest), body: `Body ${revision}`, format: 'markdown' },
  }))
  const { editor } = await openEditor()
  fireEvent.change(editor, { target: { value: 'Keep my work' } })
  pageAction('history.title')
  const dialog = screen.getByRole('dialog', { name: 'history.title' })
  const history = within(dialog)
  fireEvent.click(await history.findByRole('button', { name: /Older page/ }))
  expect(await history.findByText('Body 1')).toBeVisible()
  expect(history.getByRole('button', { name: 'history.restore' })).toBeDisabled()
  fireEvent.click(history.getAllByRole('button', { name: 'common.close' })[0])
  expect(editor).toHaveValue('Keep my work')
})

it('serializes draft writes, waits for in-flight writes before publishing, skips old queues and preserves edits made during publication', async () => {
  const first = deferred<{ draft: DocumentDraft }>()
  const publishing = deferred<{ document: Document }>()
  const saves = vi.spyOn(api, 'saveDraft').mockImplementation(async (_id, sent) => ({ draft: draftOf(sent.body, 2) }))
  saves.mockReturnValueOnce(first.promise)
  const update = vi.spyOn(api, 'updateDocument').mockReturnValue(publishing.promise)
  const { editor } = await openEditor()
  vi.useFakeTimers()
  fireEvent.change(editor, { target: { value: 'first edit' } })
  await act(async () => { await vi.advanceTimersByTimeAsync(1200) })
  expect(saves).toHaveBeenCalledTimes(1)
  fireEvent.change(editor, { target: { value: 'second edit' } })
  await act(async () => { await vi.advanceTimersByTimeAsync(1200) })
  expect(saves).toHaveBeenCalledTimes(1)
  fireEvent.click(screen.getByRole('button', { name: 'docs.publish' }))
  expect(update).not.toHaveBeenCalled()
  await act(async () => { first.resolve({ draft: draftOf('first edit') }); await first.promise })
  expect(update).toHaveBeenCalledExactlyOnceWith('doc', { title: 'Published', body: 'second edit', expectedVersion: 1, draftRevision: { seq: 1, updatedAt: draftOf('').updatedAt } })
  fireEvent.change(editor, { target: { value: 'third edit' } })
  await act(async () => { publishing.resolve({ document: { ...published, body: 'second edit', version: 2 } }); await publishing.promise })
  expect(editor).toHaveValue('third edit')
  await act(async () => { await vi.advanceTimersByTimeAsync(1200) })
  expect(saves).toHaveBeenCalledTimes(2)
  expect(saves).toHaveBeenLastCalledWith('doc', { title: 'Published', body: 'third edit', expectedVersion: 2, draftRevision: { seq: 0 } })
})

it('discard waits for in-flight drafts, cancels old queues and prevents deleted drafts from being written back', async () => {
  const first = deferred<{ draft: DocumentDraft }>()
  const saves = vi.spyOn(api, 'saveDraft').mockReturnValue(first.promise)
  const discard = vi.spyOn(api, 'discardDraft').mockResolvedValue({ removed: false })
  const { editor } = await openEditor()
  vi.useFakeTimers()
  fireEvent.change(editor, { target: { value: 'first edit' } })
  await act(async () => { await vi.advanceTimersByTimeAsync(1200) })
  fireEvent.change(editor, { target: { value: 'queued edit' } })
  expect(screen.getByRole('button', { name: 'docs.discardDraft' })).toBeDisabled()
  expect(discard).not.toHaveBeenCalled()
  await act(async () => { first.resolve({ draft: draftOf('first edit') }); await first.promise })
  fireEvent.click(screen.getByRole('button', { name: 'docs.discardDraft' }))
  await act(async () => { await vi.advanceTimersByTimeAsync(1200) })
  await act(async () => fireEvent.click(screen.getByRole('button', { name: 'docs.confirmDiscard' })))
  expect(discard).toHaveBeenCalledExactlyOnceWith('doc', { seq: 1, updatedAt: draftOf('').updatedAt }, undefined)
  expect(screen.getByText('published body')).toBeVisible()
  expect(screen.queryByRole('textbox', { name: 'docs.bodyLabel' })).toBeNull()
  await act(async () => { await vi.advanceTimersByTimeAsync(1800) })
  expect(saves).toHaveBeenCalledTimes(1)
})

it('failed publication preserves dirty text and quitting editing or navigation waits for successful draft saves', async () => {
  vi.spyOn(api, 'updateDocument').mockRejectedValue(new Error('publish failed'))
  const saves = vi.spyOn(api, 'saveDraft').mockRejectedValue(new Error('draft failed'))
  const { editor, router } = await openEditor()
  fireEvent.change(editor, { target: { value: 'keep these words' } })
  fireEvent.click(screen.getByRole('button', { name: 'docs.publish' }))
  await screen.findByText('publish failed')
  expect(editor).toHaveValue('keep these words')
  fireEvent.click(screen.getByRole('button', { name: 'docs.quitEditing' }))
  await screen.findByText('draft failed')
  expect(editor).toHaveValue('keep these words')
  const unload = new Event('beforeunload', { cancelable: true })
  window.dispatchEvent(unload)
  expect(unload.defaultPrevented).toBe(true)
  await act(async () => { await router.navigate('/away') })
  expect(screen.queryByText('Away')).not.toBeInTheDocument()
  expect(screen.getByRole('dialog')).toBeInTheDocument()
  saves.mockResolvedValue({ draft: draftOf('keep these words') })
  fireEvent.click(screen.getAllByRole('button', { name: 'common.saveChanges' }).at(-1)!)
  await screen.findByText('Away')
})

it('conflict reload explicitly adopts the server draft and resets the version for the next publication', async () => {
  const saves = vi.spyOn(api, 'saveDraft').mockResolvedValue({ draft: draftOf('local edit') })
  const update = vi.spyOn(api, 'updateDocument').mockResolvedValue({ document: { ...published, version: 3 } })
  const { editor, client } = await openEditor()
  fireEvent.change(editor, { target: { value: 'local edit' } })
  const fresh = { document: { ...published, version: 2 }, draft: { ...draftOf('server draft', 4), baseVersion: 2 } }
  act(() => client.setQueryData(['document', 'doc'], fresh))
  expect(editor).toHaveValue('local edit')
  await screen.findByText('docs.conflict')
  vi.mocked(api.getDocument).mockResolvedValue(fresh)
  fireEvent.click(screen.getByRole('button', { name: 'docs.reload' }))
  fireEvent.click(screen.getByRole('button', { name: 'docs.useServerDraft' }))
  await waitFor(() => expect(screen.getByRole('textbox', { name: 'docs.bodyLabel' })).toHaveValue('server draft'))
  fireEvent.click(screen.getByRole('button', { name: 'docs.publish' }))
  await waitFor(() => expect(update).toHaveBeenCalledWith('doc', { title: 'Published', body: 'server draft', expectedVersion: 2, draftRevision: { seq: 4, updatedAt: draftOf('').updatedAt } }))
  expect(saves).not.toHaveBeenCalled()
})

it('requires explicit review before an older draft can replace a newer publication', async () => {
  const latest = { ...published, body: 'New publication by a colleague', version: 2 }
  const stale = { ...draftOf('Older draft'), needsReview: true }
  vi.mocked(api.getDocument).mockResolvedValue({ document: latest, draft: stale })
  const save = vi.spyOn(api, 'saveDraft').mockResolvedValue({ draft: { ...stale, baseVersion: 2, needsReview: false, seq: 2 } })
  await openEditor()
  expect(screen.getByRole('button', { name: 'docs.publish' })).toBeDisabled()
  fireEvent.click(screen.getByRole('button', { name: 'docs.viewPublished' }))
  expect(await screen.findByText(latest.body)).toBeVisible()
  fireEvent.click(screen.getByRole('button', { name: 'docs.reviewDraft' }))
  fireEvent.click(screen.getByRole('button', { name: 'docs.reviewedDraft' }))
  fireEvent.click(screen.getByRole('button', { name: 'docs.confirmReviewedDraft' }))
  await waitFor(() => expect(screen.getByRole('button', { name: 'docs.publish' })).toBeEnabled())
  expect(save).toHaveBeenCalledExactlyOnceWith('doc', { title: stale.title, body: stale.body, expectedVersion: 2,
    draftRevision: { seq: stale.seq, updatedAt: stale.updatedAt }, rebaseDraft: true })
})

it('session run consent and denial are isolated by account without inheriting legacy unscoped storage', () => {
  sessionStorage.setItem('facetivo.docRun.doc', 'legacy-hash')
  allow('account-a', 'doc', 'body-hash')
  declineBody('account-a', 'doc', 'declined-hash')
  expect(allowedBy('account-a', 'doc')).toEqual(['body-hash'])
  expect(allowedBy('account-b', 'doc')).toEqual([])
  expect(declinedBody('account-b', 'doc')).toBe('')
  expect(declinedBody('account-a', 'doc')).toBe('declined-hash')
})

it('failed draft writes on forced unmount recover text from account-isolated copies', async () => {
  const saves = vi.spyOn(api, 'saveDraft').mockRejectedValue(new Error('offline'))
  const first = await openEditor()
  fireEvent.change(first.editor, { target: { value: 'recover these words' } })
  first.unmount()
  await waitFor(() => expect(saves).toHaveBeenCalled())
  const second = await openEditor()
  expect(second.editor).toHaveValue('recover these words')
  expect(screen.getByRole('button', { name: 'docs.publish' })).toBeEnabled()
})

it('trust queries do not inherit caches after account switches and old in-flight revocations do not modify new account caches', async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity } } })
  vi.mocked(api.documentTrusts).mockResolvedValueOnce({ items: [{ type: 'user', id: 'writer' }] }).mockResolvedValue({ items: [] })
  const pending = deferred<void>()
  vi.spyOn(api, 'setDocumentTrust').mockReturnValue(pending.promise)
  const { result, rerender } = renderHook(({ account }) => useDocumentTrust(account), {
    initialProps: { account: 'account-a' },
    wrapper: ({ children }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
  })
  await waitFor(() => expect(result.current.trustsWriter('writer')).toBe(true))
  let revoke!: Promise<unknown>
  act(() => { revoke = result.current.setTrustAsync('user', 'writer', false) })
  rerender({ account: 'account-b' })
  expect(result.current.trustsWriter('writer')).toBe(false)
  await act(async () => { pending.resolve(); await revoke })
  expect(client.getQueryData(['document-trust', 'account-b'])).toEqual({ items: [] })
  expect(result.current.trustsWriter('writer')).toBe(false)
})

it('failed document deletion preserves the confirmation dialog and error for retry', async () => {
  const remove = vi.fn().mockRejectedValue(new Error('delete failed'))
  render(<MemoryRouter><DocumentsPanel items={[published]} loading={false} fetching={false} hasMore={false}
    groups={[]} activeId={null} viewerId="account-a" onLoadMore={() => {}} hrefFor={(id) => '/doc/' + id}
    onNew={() => {}} onMove={() => {}} onMoveHome={async () => {}} onDelete={remove} /></MemoryRouter>)
  fireEvent.click(screen.getByRole('button', { name: 'docs.rowMenu' }))
  fireEvent.click(screen.getByText('docs.delete'))
  fireEvent.click(screen.getByRole('button', { name: 'docs.deleteConfirm' }))
  await screen.findByText('delete failed')
  expect(screen.getByRole('dialog')).toBeInTheDocument()
  remove.mockResolvedValue(undefined)
  fireEvent.click(screen.getByRole('button', { name: 'docs.deleteConfirm' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  expect(remove).toHaveBeenCalledTimes(2)
})

it('failed document moves preserve the target and dialog without claiming success', async () => {
  const move = vi.fn().mockRejectedValue(new Error('move failed'))
  render(<MemoryRouter><DocumentsPanel items={[published]} loading={false} fetching={false} hasMore={false}
    groups={[{ id: 'group', name: 'Destination' }]} activeId={null} viewerId="account-a" onLoadMore={() => {}} hrefFor={(id) => '/doc/' + id}
    onNew={() => {}} onMove={() => {}} onMoveHome={move} onDelete={async () => {}} /></MemoryRouter>)
  fireEvent.click(screen.getByRole('button', { name: 'docs.rowMenu' }))
  fireEvent.click(screen.getByText('docs.move'))
  fireEvent.click(screen.getByRole('button', { name: 'docs.moveConfirm' }))
  await screen.findByText('move failed')
  expect(screen.getByRole('dialog')).toBeInTheDocument()
  expect(screen.getByRole('radio', { name: /Destination/ })).toHaveAttribute('aria-checked', 'true')
  move.mockResolvedValue(undefined)
  fireEvent.click(screen.getByRole('button', { name: 'docs.moveConfirm' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  expect(move).toHaveBeenCalledTimes(2)
})

it('the current document explicitly shows document, writer and space trust and stops running after each is revoked', async () => {
  vi.mocked(api.getDocument).mockResolvedValue({ document: { ...published, groupId: 'group', format: 'html', body: '<style>p { color: red }</style><p>Document</p>' }, draft: null })
  let trusts: Trust[] = [
    { type: 'document', id: 'doc', bodySha256: 'published-hash' },
    { type: 'user', id: 'account-a' },
    { type: 'group', id: 'group' },
  ]
  vi.mocked(api.documentTrusts).mockImplementation(async () => ({ items: trusts }))
  const set = vi.spyOn(api, 'setDocumentTrust').mockImplementation(async (type, id, trusted) => {
    if (!trusted) trusts = trusts.filter((one) => one.type !== type || one.id !== id)
  })
  await openEditor()
  await screen.findByText('Running')
  pageAction('docs.trustSettings')
  for (const label of ['docs.scopeDocument', 'docs.scopeWriter', 'docs.scopeSpace']) {
    const row = within(screen.getByRole('dialog')).getByText(label).closest('p')!
    fireEvent.click(within(row).getByRole('button', { name: 'docs.trustedWriterStop' }))
    await waitFor(() => expect(within(row).getByRole('button', { name: 'docs.trustedWriterStop' })).toBeDisabled())
  }
  expect(set.mock.calls).toEqual([
    ['document', 'doc', false], ['user', 'account-a', false], ['group', 'group', false],
  ])
  await screen.findByText('Static')
})

it('filters only loaded branches, retains ancestors and matching descendants, and restores folder state on clear', () => {
  const nodes = [
    { ...published, id: 'root', title: 'Guide', slug: 'guide' },
    { ...published, id: 'child', parentId: 'root', title: 'Details', slug: 'needle' },
    { ...published, id: 'leaf', parentId: 'child', title: 'Examples', slug: 'examples' },
    { ...published, id: 'other', title: 'Unrelated', slug: 'unrelated' },
  ]
  const hrefFor = (id: string) => '/doc/' + id
  const load = vi.fn()
  render(<MemoryRouter><DocumentsPanel items={nodes} loading={false} fetching={false} hasMore
    groups={[]} activeId="child" viewerId="account-a" onLoadMore={load} hrefFor={hrefFor}
    onNew={() => {}} onMove={() => {}} onMoveHome={async () => {}} onDelete={async () => {}} /></MemoryRouter>)
  fireEvent.click(screen.getAllByRole('button', { name: 'docs.collapse' })[0])
  expect(screen.queryByRole('link', { name: 'Details' })).not.toBeInTheDocument()
  const search = screen.getByRole('textbox', { name: 'docs.searchLoaded' })
  fireEvent.change(search, { target: { value: 'needle' } })
  expect(screen.getByRole('link', { name: 'Guide' })).toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'Details' })).toHaveAttribute('aria-current', 'page')
  expect(screen.getByRole('link', { name: 'Examples' })).toBeInTheDocument()
  expect(screen.queryByRole('link', { name: 'Unrelated' })).not.toBeInTheDocument()
  fireEvent.change(search, { target: { value: 'not-loaded' } })
  expect(screen.getByText('common.nothingMatches')).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: 'common.clear' }))
  expect(search).toHaveValue('')
  expect(screen.queryByRole('link', { name: 'Details' })).not.toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'Unrelated' })).toBeInTheDocument()
})

it('searching or clearing the loaded tree never replaces an active dirty body or draft title', async () => {
  const save = vi.spyOn(api, 'saveDraft').mockImplementation(async (_id, sent) => ({ draft: { ...draftOf(sent.body), title: sent.title } }))
  const update = vi.spyOn(api, 'updateDocument').mockResolvedValue({ document: { ...published, title: 'Draft title', body: 'Draft body', version: 2 } })
  const hrefFor = (id: string) => '/doc/' + id
  const { editor } = await openEditor(<DocumentsPanel items={[published]} loading={false} fetching={false} hasMore={false}
    groups={[]} activeId="doc" viewerId="account-a" onLoadMore={() => {}} hrefFor={hrefFor}
    onNew={() => {}} onMove={() => {}} onMoveHome={async () => {}} onDelete={async () => {}} />)
  fireEvent.change(editor, { target: { value: 'Draft body' } })
  const title = screen.getByRole('textbox', { name: 'docs.titleLabel' })
  fireEvent.change(title, { target: { value: 'Draft title' } })
  const search = screen.getByRole('textbox', { name: 'docs.searchLoaded' })
  fireEvent.change(search, { target: { value: 'missing' } })
  fireEvent.keyDown(search, { key: 'Escape' })
  expect(search).toHaveValue('')
  expect(screen.getByRole('textbox', { name: 'docs.bodyLabel' })).toBe(editor)
  expect(editor).toHaveValue('Draft body')
  expect(title).toHaveValue('Draft title')
  expect(screen.getByText('docs.unsaved')).toBeInTheDocument()
  expect(save).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', { name: 'docs.publish' }))
  await waitFor(() => expect(update).toHaveBeenCalledWith('doc', { title: 'Draft title', body: 'Draft body', expectedVersion: 1, draftRevision: { seq: 0 } }))
  const article = await screen.findByRole('heading', { name: 'Draft title' })
  expect(article).toHaveFocus()
  expect(screen.getByText('Draft body')).toBeVisible()
  expect(screen.queryByRole('button', { name: 'docs.quitEditing' })).toBeNull()
})

it('source, split and preview controls preserve the source instance, dirty text, split preference and restored focus', async () => {
  localStorage.setItem('facetivo.docSplit', '63')
  vi.spyOn(api, 'saveDraft').mockImplementation(async (_id, sent) => ({ draft: draftOf(sent.body) }))
  const { editor } = await openEditor()
  fireEvent.change(editor, { target: { value: 'Keep source state' } })
  const split = screen.getByRole('separator', { name: 'docs.split' })
  expect(split).toHaveAttribute('aria-valuenow', '63')
  fireEvent.keyDown(split, { key: 'ArrowRight' })
  expect(split).toHaveAttribute('aria-valuenow', '68')
  expect(localStorage.getItem('facetivo.docSplit')).toBe('68')
  editor.focus()
  fireEvent.click(screen.getByRole('button', { name: 'docs.viewPreview' }))
  expect(screen.queryByRole('textbox', { name: 'docs.bodyLabel' })).not.toBeInTheDocument()
  expect(editor.isConnected).toBe(true)
  fireEvent.click(screen.getByRole('button', { name: 'docs.viewSource' }))
  expect(screen.getByRole('textbox', { name: 'docs.bodyLabel' })).toBe(editor)
  expect(editor).toHaveFocus()
  expect(editor).toHaveValue('Keep source state')
  fireEvent.click(screen.getByRole('button', { name: 'docs.viewSource' }))
  expect(screen.queryByRole('separator')).not.toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: 'docs.viewSplit' }))
  expect(screen.getByRole('separator')).toHaveAttribute('aria-valuenow', '68')
  fireEvent.click(screen.getByRole('button', { name: 'docs.viewPreview' }))
  expect(screen.getByRole('button', { name: 'docs.viewPreview' })).toHaveAttribute('aria-pressed', 'true')
  fireEvent.click(screen.getByRole('button', { name: 'docs.viewSource' }))
  expect(screen.getByRole('textbox', { name: 'docs.bodyLabel' })).toBe(editor)
  expect(editor).toHaveValue('Keep source state')
  expect(screen.getByText('docs.unsaved')).toBeInTheDocument()
})

it('keeps the document editor open when Escape is pressed in the title field', async () => {
  const save = vi.spyOn(api, 'saveDraft').mockResolvedValue({ draft: draftOf('published body') })
  await openEditor()
  const title = screen.getByRole('textbox', { name: 'docs.titleLabel' })
  fireEvent.change(title, { target: { value: 'Still editing' } })
  await act(async () => { fireEvent.keyDown(title, { key: 'Escape' }) })
  expect(title).toBeVisible()
  expect(title).toHaveValue('Still editing')
  expect(save).not.toHaveBeenCalled()
})

it('reads the published title and timestamp even when the published body is empty', async () => {
  const document = { ...published, title: 'Published without a body', body: '' }
  vi.mocked(api.getDocument).mockResolvedValue({ document, draft: { ...draftOf('Draft body'), title: 'Draft title' } })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity } } })
  const router = createMemoryRouter([{ path: '/doc', element: <DocumentEditor id="doc" onSaved={() => {}} /> }], { initialEntries: ['/doc'] })
  render(<QueryClientProvider client={client}><RouterProvider router={router} /></QueryClientProvider>)
  expect(await screen.findByRole('heading', { name: document.title })).toBeVisible()
  expect(screen.getByText('docs.publishedAt')).toBeVisible()
  expect(screen.getByText('docs.savedDraftNotice')).toBeVisible()
  expect(screen.queryByText('Draft body')).toBeNull()
})

it('reading never publishes an unseen draft and review opens the correct editable copy', async () => {
  const update = vi.spyOn(api, 'updateDocument')
  vi.mocked(api.getDocument).mockResolvedValue({ document: published, draft: draftOf('Unpublished body') })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity } } })
  const router = createMemoryRouter([{ path: '/doc', element: <DocumentEditor id="doc" onSaved={() => {}} /> }], { initialEntries: ['/doc'] })
  render(<QueryClientProvider client={client}><RouterProvider router={router} /></QueryClientProvider>)
  await screen.findByRole('heading', { name: 'Published', level: 1 })
  expect(screen.getByText('published body')).toBeVisible()
  expect(screen.queryByRole('group', { name: 'docs.views' })).toBeNull()
  expect(screen.queryByRole('button', { name: 'docs.publish' })).toBeNull()
  fireEvent.keyDown(document.body, { key: 's', ctrlKey: true })
  fireEvent.keyDown(document.body, { key: 's', metaKey: true })
  expect(update).not.toHaveBeenCalled()
  pageAction('docs.settings')
  const settings = within(screen.getByRole('dialog', { name: 'docs.documentSettings' }))
  expect(settings.getByText('docs.audienceOwner')).toBeVisible()
  expect(settings.queryByRole('combobox')).toBeNull()
  expect(settings.queryByText('#published')).toBeNull()
  fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
  fireEvent.click(screen.getByRole('button', { name: 'docs.reviewDraft' }))
  const editor = await screen.findByRole('textbox', { name: 'docs.bodyLabel' })
  expect(editor).toHaveValue('Unpublished body')
  const saveDraft = vi.spyOn(api, 'saveDraft').mockResolvedValue({ draft: draftOf('Saved by shortcut', 2) })
  fireEvent.change(editor, { target: { value: 'Saved by shortcut' } })
  fireEvent.keyDown(editor, { key: 's', ctrlKey: true })
  await waitFor(() => expect(saveDraft).toHaveBeenCalledExactlyOnceWith('doc', { title: 'Published', body: 'Saved by shortcut', expectedVersion: 1, draftRevision: { seq: 1, updatedAt: draftOf('').updatedAt } }))
  expect(update).not.toHaveBeenCalled()
  expect(screen.getByRole('button', { name: 'docs.publish' })).toBeEnabled()
  pageAction('docs.settings')
  expect(within(screen.getByRole('dialog')).getByRole('combobox', { name: 'docs.visibility' })).toHaveValue('private')
})

it('read-only access shows the deployment audience and permits copying the source', async () => {
  vi.mocked(api.getDocument).mockResolvedValue({ document: { ...published, ownerId: 'other', visibility: 'public', canEdit: false }, draft: null })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity } } })
  const router = createMemoryRouter([{ path: '/doc', element: <DocumentEditor id="doc" initialEdit onSaved={() => {}} /> }], { initialEntries: ['/doc'] })
  render(<QueryClientProvider client={client}><RouterProvider router={router} /></QueryClientProvider>)
  await screen.findByRole('heading', { name: 'Published' })
  expect(screen.queryByRole('button', { name: /^docs\.(modeEdit|reviewDraft)$/ })).toBeNull()
  expect(screen.queryByRole('button', { name: 'docs.publish' })).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: 'docs.documentMenu' }))
  expect(screen.getByRole('menuitem', { name: 'docs.copySource' })).toBeVisible()
  fireEvent.click(screen.getByRole('menuitem', { name: 'docs.settings' }))
  const settings = within(screen.getByRole('dialog', { name: 'docs.documentSettings' }))
  expect(settings.getByText('docs.audienceDeployment')).toBeVisible()
  expect(settings.queryByRole('combobox')).toBeNull()
})

it.each(['page', 'panel'] as const)('keeps phone document %s read-only even when the route requests editing', async (variant) => {
  vi.mocked(api.getDocument).mockResolvedValue({ document: published, draft: draftOf('Draft body') })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const router = createMemoryRouter([{ path: '/doc', element: <DocumentEditor id="doc" variant={variant} initialEdit readOnly onSaved={() => {}} /> }],
    { initialEntries: ['/doc?edit=1'] })
  render(<QueryClientProvider client={client}><RouterProvider router={router} /></QueryClientProvider>)
  expect(await screen.findByText('published body')).toBeVisible()
  expect(screen.queryByText('Draft body')).toBeNull()
  expect(screen.queryByRole('button', { name: /^docs.(modeEdit|reviewDraft|publish)$/ })).toBeNull()
  pageAction('docs.visibility')
  expect(within(screen.getByRole('dialog')).queryByRole('combobox')).toBeNull()
})

it('changing the personal audience can be retried and preserves the draft and published body', async () => {
  const held = draftOf('Unpublished changes')
  vi.mocked(api.getDocument).mockResolvedValue({ document: published, draft: held })
  const setAudience = vi.spyOn(api, 'updateDocument').mockRejectedValueOnce(new Error('Access change failed'))
    .mockResolvedValueOnce({ document: { ...published, visibility: 'public', version: 2 } })
  const { client, editor } = await openEditor()
  pageAction('docs.settings')
  const settings = within(screen.getByRole('dialog', { name: 'docs.documentSettings' }))
  const select = settings.getByRole('combobox', { name: 'docs.visibility' })
  expect(select).toHaveValue('private')
  fireEvent.change(select, { target: { value: 'public' } })
  await settings.findByText('Access change failed')
  expect(select).toHaveValue('private')
  fireEvent.change(select, { target: { value: 'public' } })
  await waitFor(() => expect(select).toHaveValue('public'))
  expect(setAudience).toHaveBeenLastCalledWith('doc', { visibility: 'public', expectedVersion: 1 })
  expect(client.getQueryData(['document', 'doc'])).toEqual({ document: { ...published, visibility: 'public', version: 2 }, draft: held })
  fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
  const saves = vi.spyOn(api, 'saveDraft').mockResolvedValue({ draft: draftOf('After changing access', 2) })
  fireEvent.change(editor, { target: { value: 'After changing access' } })
  fireEvent.click(screen.getByRole('button', { name: 'docs.quitEditing' }))
  await waitFor(() => expect(saves).toHaveBeenCalled())
  expect(screen.queryByText('docs.conflict')).toBeNull()
  expect(await screen.findByRole('button', { name: 'docs.reviewDraft' })).toBeVisible()
})

it.each(['private', 'public'] as const)('the group controls the audience even when the stored visibility is %s', async (visibility) => {
  vi.mocked(api.getDocument).mockResolvedValue({ document: { ...published, groupId: 'group', visibility }, draft: null })
  await openEditor()
  pageAction('docs.settings')
  const settings = within(screen.getByRole('dialog', { name: 'docs.documentSettings' }))
  expect(settings.getByText('docs.audienceGroup')).toBeVisible()
  expect(settings.queryByRole('combobox')).toBeNull()
  expect(settings.queryByText('docs.audienceDeployment')).toBeNull()
})
