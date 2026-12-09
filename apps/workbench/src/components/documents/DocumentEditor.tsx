import { lazy, Suspense, useCallback, useEffect, useId, useMemo, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, workbenchApi as api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { createPortal } from 'react-dom'
import type { Document, DocumentDraft, DocumentFormat, DocumentVersion, DocumentVersionSummary, DocumentVisibility } from '@console/types'
import { useUnsavedNavigation } from '../../pages/shell/Pane'
import { useSpaceOrNull } from '../../state/space'
import {
  ArrowUpRightIcon,
  ClockIcon,
  CopyIcon,
  CodeIcon,
  SettingsIcon,
  ShareIcon,
  NotePenIcon,
} from '@console/components/icons'
import Markdown from '../content/Markdown'
import { MobileEditNotice } from '../MobileEditNotice'
import { useTheme } from '@console/state/theme'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'
import { Button, Field, Menu, Modal, Select } from '@console/components/ui'
import VersionHistory from '../VersionHistory'
import { copyText } from '../../clipboard'
import { allow, allowedBy, declineBody, declinedBody, revokeAllowed } from './runConsent'
import { useDocumentTrust } from '../../state/documentTrust'
import { RunDocumentDialog, type RunScope } from './RunDocumentDialog'
import { decideRun } from './runDecision'
import { inspectMarkup, needsFrame } from './inspectMarkup'
import type { AskFailure } from './ScriptedDocument'
import './document-workspace.css'

// The editor is a dependency the size of a small application, and it is only needed on this page.
const SourceEditor = lazy(() => import('./SourceEditor'))

// Reading a page as HTML means parsing it, and a parser is its own dependency. A markdown page
// never asks for it, so it arrives with the first page declared as markup. The pane comes with it:
// what to do with markup — and whether to run it — is that pane's business, not the editor's.
const HtmlPane = lazy(() => import('./HtmlPane'))

function HistoricalHtmlPreview({ version, body, groupId }: { version: number; body: string; groupId: string }) {
  const { t } = useI18n()
  const hintId = useId()
  const [running, setRunning] = useState(false)
  const [failure, setFailure] = useState<AskFailure | null>(null)

  return <>
    <div className="wb-doc-history-controls">
      <p id={hintId}>{t('history.runHtmlHint')}</p>
      <Button size="sm" aria-describedby={hintId} onClick={() => {
        setFailure(null)
        setRunning(!running)
      }}>{t(running ? 'history.staticHtml' : 'history.runHtml')}</Button>
    </div>
    {running && failure ? <p className="field-error" role="status">{failure.label
      ? t('docs.askFailedAt', { label: failure.label, code: failure.code })
      : t('docs.askFailed', { code: failure.code })}</p> : null}
    <Suspense fallback={<p role="status">{t('history.loadingPreview')}</p>}>
      <HtmlPane text={body} running={running} onFailure={setFailure}
        frameTitle={t('history.htmlFrame', { version })} queryGroupId={groupId} />
    </Suspense>
  </>
}

type SaveState = 'clean' | 'saving' | 'conflict' | 'failed'

type DocMode = 'edit' | 'read'

const SPLIT_KEY = 'facetivo.docSplit'
// How long typing has to pause before the preview catches up.
const PREVIEW_MS = 180
// How often the draft is written to the server. Short enough that closing the tab costs a sentence
// at most, long enough that a paragraph is one write rather than two hundred.
const DRAFT_MS = 1200

// One page: a title, a body, and the preview of that body.
//
// The preview is the same renderer a reply uses, on purpose. A document and a conversation that
// drew the same fence two different ways would be two products wearing one name, and the chart
// block is exactly where that difference would show.
export default function DocumentEditor({
  id,
  onSaved,
  onRemoved,
  headSlot,
  directoryHref,
  readingHref,
  variant = 'page',
  initialEdit = false,
  readOnly = false,
  showOpenDocument = true,
}: {
  // The page's identity: a URL carries this, not the name it is called by, because a name only
  // means something inside one tree.
  id: string
  onSaved: (doc: Document) => void
  onRemoved?: () => void
  // Where the tree this page sits in lives, on a phone: the page is the screen there, and the way
  // back to the list is a step back rather than a drawer over the text. Absent in a panel, which
  // already has a parent surface behind it.
  // The row this page's title belongs to: the page hands out a slot at the head of its content, and
  // the editor writes its title, its save state and its actions into it. Absent where the editor is
  // the whole surface, and it then draws the row itself.
  initialEdit?: boolean
  readOnly?: boolean
  showOpenDocument?: boolean
  headSlot?: HTMLElement | null
  directoryHref?: string
  readingHref?: string
  // Where the page is being shown, not what it is: `page` is the whole window, `panel` is the
  // column beside a conversation. It changes the chrome's padding and nothing else — how many
  // surfaces fit is measured, because a panel can be dragged and maximized.
  variant?: 'page' | 'panel'
}) {
  const { t, relative, dateTime, errorText } = useI18n()
  const { push } = useToast()
  const space = useSpaceOrNull()
  const { choice } = useTheme()
  const { user } = useAuth()
  const client = useQueryClient()
  // Polled rather than pushed: a page can be written from somewhere else — a run editing it, another
  // tab — and a pane that shows a copy of what the page was when it was opened is a pane that lies.
  // The day this is too much traffic, this line becomes an event stream and nothing else changes.
  const page = useQuery({
    queryKey: ['document', id],
    queryFn: () => api.getDocument(id),
    refetchInterval: 3000,
  })

  const [title, setTitle] = useState('')
  const [visibilityProblem, setVisibilityProblem] = useState('')
  const [changingVisibility, setChangingVisibility] = useState(false)
  // How the body is read. It is decided when the page is made and never afterwards: the same
  // characters read as markdown and read as html are two different pages, and switching between
  // them is not a conversion.
  const [format, setFormat] = useState<DocumentFormat>('markdown')
  // The text the editor holds, and the text the preview draws. They are apart because a keystroke
  // must not re-render a page: parsing the whole document — fences and charts included — on every
  // character is work that starves the editor itself and, at speed, scrambles what it receives.
  const text = useRef('')
  const [preview, setPreview] = useState('')
  const recoveryKey = `facetivo.docDraft.${encodeURIComponent(user?.id ?? '')}.${encodeURIComponent(id)}`
  const [state, setState] = useState<SaveState>('clean')
  const [draftWriting, setDraftWriting] = useState(false)
  const [publicationFailed, setPublicationFailed] = useState(false)
  const [problem, setProblem] = useState('')
  // A draft is a real row on the server, written while somebody types and deleted when they
  // publish. What is on screen is not what the page says until then — a page nobody should see
  // changing does not change under them while its author is halfway through a sentence.
  const [hasDraft, setHasDraft] = useState(false)
  // When the copy on screen was last written. "Draft" as a word says nothing a person cannot see
  // from the two buttons beside it; the time says the one thing they came to the header to find out.
  const [draftAt, setDraftAt] = useState('')
  // Discarding is the one action here that cannot be undone, so it asks in a dialog rather than on
  // the second click of a button — there is no second click to speak of once it is in a menu.
  const [askingDiscard, setAskingDiscard] = useState(false)
  const [discardProblem, setDiscardProblem] = useState('')
  const [discardChanged, setDiscardChanged] = useState(false)
  const discardRevision = useRef<Pick<DocumentDraft, 'seq' | 'updatedAt'> | null>(null)
  const discardPageVersion = useRef<number | undefined>(undefined)
  const discardOpen = useRef(false)
  const draftTimer = useRef(0)
  // What the editor holds, kept where a cleanup can still read it. Leaving the page is a cancel:
  // the timer that would have written the last paragraph is thrown away with the component, so the
  // paragraph has to be written on the way out or it is gone.
  const latest = useRef({ title: '', body: '' })
  const dirty = useRef(false)
  const [unsaved, setUnsaved] = useState(false)
  const navigation = useUnsavedNavigation(!readOnly && (unsaved || state === 'saving'))
  const { afterSave } = navigation
  const readOnlyNow = useRef(readOnly)
  readOnlyNow.current = readOnly
  const writes = useRef<Promise<unknown>>(Promise.resolve())
  const writeEpoch = useRef(0)
  const barrier = useRef<'publish' | 'reload' | 'restore' | null>(null)
  const conflicted = useRef(false)
  conflicted.current = state === 'conflict'
  const pendingWrites = useRef(0)
  const [askingReload, setAskingReload] = useState(false)
  const [trustOpen, setTrustOpen] = useState(false)
  const previewTimer = useRef(0)
  // How much of the page the editor gets. A document is read as much as it is written, and a chart
  // in a half-width preview is a chart nobody can read — so the split is the reader's to set, and
  // is remembered because it is a preference rather than a state.
  const [split, setSplit] = useState(() => storedSplit())
  // Opening a page is reading it. Editing is a thing somebody asks for, not a place a link lands:
  // remembering the last mode meant clicking a page could put you in an editor because you happened
  // to have edited something else earlier. The mode lives for as long as this page is open.
  const [mode, setMode] = useState<DocMode>(initialEdit && !readOnly ? 'edit' : 'read')
  const returnToReading = useCallback(() => {
    setMode('read')
    if (readingHref) afterSave(readingHref, { replace: true, preventScrollReset: true })
  }, [afterSave, readingHref])
  const [settingsOpen, setSettingsOpen] = useState(false)
  const [historyOpen, setHistoryOpen] = useState(false)
  // A page that could not read its data says so here, on the pane's own edge. It is the
  // application's notice about somebody's document, so it sits outside the document: inside it, it
  // would cover the text it is describing and read as part of the page.
  const [askFailure, setAskFailure] = useState<AskFailure | null>(null)
  // Storage is the answer for "may this page run"; this is what makes the render after an answer
  // happen now rather than at the next keystroke.
  const [, bump] = useState(0)
  // The question is asked in a dialog, and a dialog that reopened on every render would be worse
  // than the row it replaced: this is the reader asking for it again after saying no.
  const [askAgain, setAskAgain] = useState(false)
  const reading = readOnly || mode === 'read' || page.data?.document.canEdit === false
  // The preview beside the source is the page; widening it is a way of reading that page, not a
  // third room. Which is why the control for it sits in the preview's own corner.
  const [widePreview, setWidePreview] = useState(false)
  const [sourceOnly, setSourceOnly] = useState(false)
  const rootElement = useRef<HTMLElement>(null)
  const headerElement = useRef<HTMLElement>(null)
  const titleField = useRef<HTMLInputElement>(null)
  const articleTitle = useRef<HTMLHeadingElement>(null)
  const wasEditing = useRef(false)
  const sourceFocus = useRef<HTMLElement | null>(null)
  const panes = useRef<HTMLDivElement>(null)
  const watch = useRef<ResizeObserver | null>(null)
  const dragging = useRef(false)
  // Two surfaces need two readable columns. Below this the editor gets the whole box and the
  // preview is one click away, which is the only honest layout for a 480px column — and a column
  // that has been dragged wider gets the split back on its own.
  const [roomForTwo, setRoomForTwo] = useState(true)
  // Two panes need two readable columns; widening the preview is the reader saying "one will do".
  const twoUp = roomForTwo && !widePreview && !sourceOnly

  // What the editor last took from the server. Polling hands back the same page over and over, and
  // an effect keyed on the object would reset what somebody is typing every three seconds.
  //
  // A draft has its own order (`seq`) because a run writes there rather than publishing: a page that
  // only ever changed in its draft would look unchanged by `version` alone, and the pane would sit
  // on text nobody is writing any more.
  const applied = useRef<{ id: string; version: number; draftSeq: number; draftUpdatedAt?: string } | null>(null)
  const draftWriteVersion = useCallback(() => {
    const snapshot = applied.current
    return {
      expectedVersion: snapshot?.version ?? 0,
      draftRevision: { seq: snapshot?.draftSeq ?? 0, updatedAt: snapshot?.draftUpdatedAt },
    }
  }, [])
  const [reviewedVersion, setReviewedVersion] = useState<ReturnType<typeof draftWriteVersion> | null>(null)
  const needsReview = page.data?.draft?.needsReview === true

  // A callback ref, not an effect: the first render is the loading shell, and a `useEffect` would
  // have attached the watcher to a node that is replaced the moment the page arrives — leaving the
  // layout stuck on whatever it guessed. Watch the currently mounted document body.
  const attachRoot = useCallback((node: HTMLElement | null) => {
    rootElement.current = node
    watch.current?.disconnect()
    if (!node) return
    const observer = new ResizeObserver(([entry]) => {
      setRoomForTwo(entry.contentRect.width >= 720)
    })
    observer.observe(node)
    watch.current = observer
  }, [])

  useEffect(() => () => watch.current?.disconnect(), [])

  useEffect(() => {
    const loaded = page.data?.document
    if (!loaded) return
    if (barrier.current || pendingWrites.current > 0) return
    const draftSeq = page.data?.draft?.seq ?? 0
    const draftUpdatedAt = page.data?.draft?.updatedAt
    const seen = applied.current
    // A recreated draft can reuse a sequence number. Its timestamp identifies the new copy.
    if (seen && seen.id === loaded.id && loaded.version === seen.version && draftSeq === seen.draftSeq && draftUpdatedAt === seen.draftUpdatedAt) {
      return
    }
    if (seen && seen.id === loaded.id && loaded.version < seen.version) return

    // Somebody is typing this page and it changed underneath them. Their text is not thrown away
    // and the newer text is not hidden either: it is a conflict, which has a way out in each
    // direction. (The server arbitrates the writes; this is about what the pane shows.)
    if (seen && seen.id === loaded.id && dirty.current) {
      window.clearTimeout(draftTimer.current)
      writeEpoch.current += 1
      setState('conflict')
      return
    }

    // An unfinished copy wins: opening a page is coming back to where you were, not to the last
    // thing you published.
    const unfinished = page.data?.draft ?? null
    const shown = unfinished ?? loaded
    applied.current = { id: loaded.id, version: loaded.version, draftSeq, draftUpdatedAt }
    setTitle(shown.title)
    setPreview(shown.body)
    text.current = shown.body
    setFormat(loaded.format)
    setState('clean')
    setProblem('')
    setHasDraft(Boolean(unfinished))
    setDraftAt(unfinished?.updatedAt ?? '')
    latest.current = { title: shown.title, body: shown.body }
    dirty.current = false
    setUnsaved(false)
    if (!seen) {
      try {
        const raw = sessionStorage.getItem(recoveryKey)
        const recovered = raw ? JSON.parse(raw) : null
        if (recovered && typeof recovered.title === 'string' && typeof recovered.body === 'string' && typeof recovered.version === 'number') {
          if (recovered.title === shown.title && recovered.body === shown.body) {
            sessionStorage.removeItem(recoveryKey)
          } else {
            latest.current = { title: recovered.title, body: recovered.body }
            text.current = recovered.body
            setTitle(recovered.title)
            setPreview(recovered.body)
            dirty.current = true
            setUnsaved(true)
            setHasDraft(true)
            setMode('edit')
            const sameDraft = (recovered.draftRevision?.seq ?? 0) === draftSeq &&
              recovered.draftRevision?.updatedAt === draftUpdatedAt
            setState(recovered.version === loaded.version && sameDraft ? 'failed' : 'conflict')
          }
        }
      } catch {
        // Keep server content when the local recovery copy cannot be read.
      }
    }
  }, [page.data, recoveryKey])

  const markDirty = useCallback((value: boolean) => {
    dirty.current = value
    setUnsaved(value)
    try {
      if (value) sessionStorage.setItem(recoveryKey, JSON.stringify({ ...latest.current, version: draftWriteVersion().expectedVersion,
        draftRevision: draftWriteVersion().draftRevision }))
      else sessionStorage.removeItem(recoveryKey)
    } catch {
      // When storage is unavailable, the leave guard warns about unsaved changes.
    }
  }, [draftWriteVersion, recoveryKey])

  const writeDraft = useCallback((confirmed?: NonNullable<typeof reviewedVersion>): Promise<boolean> => {
    const epoch = writeEpoch.current
    const write = writes.current.then(async () => {
      if (readOnlyNow.current || epoch !== writeEpoch.current || barrier.current || discardOpen.current || conflicted.current) return false
      if (!confirmed && !dirty.current) return true
      const sent = { ...latest.current }
      pendingWrites.current += 1
      setDraftWriting(true)
      setPublicationFailed(false)
      try {
        const expected = confirmed ?? draftWriteVersion()
        const { draft: saved } = await api.saveDraft(id, { ...sent, ...expected, ...(confirmed ? { rebaseDraft: true } : {}) })
        void client.invalidateQueries({ queryKey: ['documents', 'library'] })
        setDraftAt(saved.updatedAt)
        setHasDraft(true)
        await client.cancelQueries({ queryKey: ['document', id] })
        const cached = client.getQueryData<{ document: Document; draft: DocumentDraft | null }>(['document', id])
        const changedElsewhere = Boolean(cached && cached.document.version !== expected.expectedVersion)
        applied.current = { id, version: expected.expectedVersion, draftSeq: saved.seq, draftUpdatedAt: saved.updatedAt }
        if (cached) {
          client.setQueryData(['document', id], { ...cached, draft: saved })
          if (!cached.document.published && cached.draft?.title !== saved.title) {
            void client.invalidateQueries({ queryKey: ['documents', cached.document.groupId ?? ''], exact: true })
          }
        }
        markDirty(latest.current.title !== sent.title || latest.current.body !== sent.body)
        if (saved.bodySha256) allow(user?.id ?? '', id, saved.bodySha256)
        if (changedElsewhere && !barrier.current) {
          markDirty(true)
          setState('conflict')
        } else if (!barrier.current) {
          setState('clean')
          setProblem('')
        }
        return true
      } catch (error) {
        markDirty(true)
        setState(error instanceof ApiError && error.status === 409 ? 'conflict' : 'failed')
        setProblem(errorText(error))
        return false
      } finally {
        pendingWrites.current -= 1
        setDraftWriting(false)
      }
    })
    writes.current = write
    return write
  }, [client, draftWriteVersion, errorText, id, markDirty, user?.id])

  const queueDraft = useCallback(() => {
    markDirty(true)
    window.clearTimeout(draftTimer.current)
    if (!barrier.current && !discardOpen.current && !conflicted.current) draftTimer.current = window.setTimeout(() => void writeDraft(), DRAFT_MS)
  }, [markDirty, writeDraft])

  const previousReadOnly = useRef(readOnly)
  useEffect(() => {
    const resumedEditing = previousReadOnly.current && !readOnly && mode === 'edit'
    previousReadOnly.current = readOnly
    if (readOnly) window.clearTimeout(draftTimer.current)
    else if (resumedEditing && state === 'clean' && dirty.current) queueDraft()
  }, [readOnly, mode, state, queueDraft])

  useEffect(() => () => {
    window.clearTimeout(draftTimer.current)
    window.clearTimeout(previewTimer.current)
    void writes.current.then(async () => {
      if (!readOnlyNow.current && !conflicted.current && dirty.current) {
        await api.saveDraft(id, { ...latest.current, ...draftWriteVersion() })
      }
    }).catch(() => {})
  }, [draftWriteVersion, id])

  const publish = useCallback(async () => {
    if (reading || !hasDraft || barrier.current || state === 'conflict' || needsReview) return
    barrier.current = 'publish'
    setPublicationFailed(false)
    writeEpoch.current += 1
    window.clearTimeout(draftTimer.current)
    const sent = { ...latest.current }
    setState('saving')
    const operation = writes.current.then(async () => {
      try {
        const { document: saved } = await api.updateDocument(id, { ...sent, ...draftWriteVersion() })
        await client.cancelQueries({ queryKey: ['document', id] })
        const unchanged = latest.current.title === sent.title && latest.current.body === sent.body
        if (unchanged) {
          latest.current = { title: saved.title, body: saved.body }
          text.current = saved.body
          setTitle(saved.title)
          setPreview(saved.body)
        }
        applied.current = { id, version: saved.version, draftSeq: 0 }
        markDirty(!unchanged)
        client.setQueryData(['document', id], { document: saved, draft: null })
        void client.invalidateQueries({ queryKey: ['documents'] })
        setState('clean')
        setProblem('')
        setHasDraft(!unchanged)
        setDraftAt('')
        if (unchanged) returnToReading()
        onSaved(saved)
        return true
      } catch (error) {
        markDirty(true)
        setHasDraft(true)
        setPublicationFailed(true)
        setState(error instanceof ApiError && error.status === 409 ? 'conflict' : 'failed')
        setProblem(errorText(error))
        return false
      } finally {
        barrier.current = null
      }
    })
    writes.current = operation
    if (await operation && dirty.current) queueDraft()
  }, [client, draftWriteVersion, errorText, hasDraft, onSaved, id, state, markDirty, needsReview, queueDraft, reading, returnToReading])

  // The conversation and its artifact share a window. Only the editor receiving the shortcut may act.
  const ownsShortcut = useCallback((event: KeyboardEvent) => {
    if (reading || event.defaultPrevented) return false
    const target = event.target
    if (!(target instanceof Element) || target.closest('[role="dialog"], [role="menu"]')) return false
    return rootElement.current?.contains(target) || headerElement.current?.contains(target) || (variant === 'page' && target === document.body)
  }, [reading, variant])

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 's' && ownsShortcut(event)) {
        event.preventDefault()
        window.clearTimeout(draftTimer.current)
        void writeDraft()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [writeDraft, ownsShortcut])

  const onBody = (next: string) => {
    if (readOnly || barrier.current === 'reload') return
    text.current = next
    latest.current.body = next
    setHasDraft(true)
    window.clearTimeout(previewTimer.current)
    previewTimer.current = window.setTimeout(() => setPreview(next), PREVIEW_MS)
    queueDraft()
  }

  const onTitle = (next: string) => {
    if (readOnly) return
    setTitle(next)
    latest.current.title = next
    setHasDraft(true)
    queueDraft()
  }

  const applyServer = (fresh: { document: Document; draft: DocumentDraft | null }, useDraft: boolean) => {
    const held = useDraft ? fresh.draft : null
    const shown = held ?? fresh.document
    window.clearTimeout(previewTimer.current)
    applied.current = { id, version: fresh.document.version, draftSeq: fresh.draft?.seq ?? 0, draftUpdatedAt: fresh.draft?.updatedAt }
    latest.current = { title: shown.title, body: shown.body }
    text.current = shown.body
    setTitle(shown.title)
    setPreview(shown.body)
    setFormat(fresh.document.format)
    setHasDraft(Boolean(held))
    setDraftAt(held?.updatedAt ?? '')
    markDirty(false)
    setState('clean')
    setProblem('')
    client.setQueryData(['document', id], fresh)
  }

  const reload = async (useDraft: boolean) => {
    if (readOnly || barrier.current || (!useDraft && discardChanged)) return
    barrier.current = 'reload'
    setDiscardProblem('')
    setPublicationFailed(false)
    writeEpoch.current += 1
    window.clearTimeout(draftTimer.current)
    setState('saving')
    const operation = writes.current.then(async () => {
      try {
        const fresh = await api.getDocument(id)
        if (!useDraft) {
          const { removed } = await api.discardDraft(id, discardRevision.current, discardPageVersion.current)
          await client.cancelQueries({ queryKey: ['document', id] })
          if (removed) {
            markDirty(false)
            discardOpen.current = false
            setAskingDiscard(false)
            setAskingReload(false)
            void client.invalidateQueries({ queryKey: ['documents'] })
            if (directoryHref) afterSave(directoryHref, { replace: true })
            onRemoved?.()
            return true
          }
          if (discardPageVersion.current !== undefined) push('info', t('docs.unpublishedPageKept'))
        }
        applyServer(useDraft ? fresh : { ...fresh, draft: null }, useDraft)
        void client.invalidateQueries({ queryKey: ['documents', 'library'] })
        if (!useDraft && !fresh.document.published) {
          void client.invalidateQueries({ queryKey: ['documents', fresh.document.groupId ?? ''], exact: true })
        }
        setAskingDiscard(false)
        discardOpen.current = false
        setAskingReload(false)
        if (!useDraft) {
          returnToReading()
          void client.invalidateQueries({ queryKey: ['document', id], exact: true })
        }
        return true
      } catch (error) {
        if (useDraft) {
          markDirty(true)
          setState('failed')
          setProblem(errorText(error))
        } else {
          if (error instanceof ApiError && error.status === 409) {
            setState(dirty.current ? 'conflict' : state)
            setDiscardChanged(true)
            setDiscardProblem(t('docs.discardDraftChanged'))
            void page.refetch()
          } else {
            setState(state)
            setDiscardProblem(errorText(error))
          }
        }
        return false
      } finally {
        barrier.current = null
      }
    })
    writes.current = operation
    await operation
  }

  const discard = () => reload(false)
  const openDraftDialog = (kind: 'discard' | 'reload') => {
    if (barrier.current || pendingWrites.current > 0) return
    const current = page.data?.draft
    const document = page.data?.document
    discardRevision.current = current ? { seq: current.seq, updatedAt: current.updatedAt } : null
    discardPageVersion.current = document?.published === false && document.ownerId === user?.id ? document.version : undefined
    discardOpen.current = true
    window.clearTimeout(draftTimer.current)
    setDiscardChanged(false)
    setDiscardProblem('')
    if (kind === 'discard') setAskingDiscard(true)
    else setAskingReload(true)
  }
  const closeDraftDialog = () => {
    if (barrier.current) return
    discardOpen.current = false
    setAskingDiscard(false)
    setAskingReload(false)
    setDiscardProblem('')
    if (dirty.current && state === 'clean') queueDraft()
  }

  const restoreVersion = async (revision: number, expectedVersion: number) => {
    if (readOnly || !page.data?.document.canEdit || barrier.current || dirty.current || hasDraft || page.data.draft) {
      throw new Error(t('history.draftHint'))
    }
    barrier.current = 'restore'
    writeEpoch.current += 1
    window.clearTimeout(draftTimer.current)
    setState('saving')
    const operation = writes.current.then(async () => {
      try {
        const { document: saved } = await api.restoreDocumentVersion(id, revision, expectedVersion)
        await client.cancelQueries({ queryKey: ['document', id] })
        const cached = client.getQueryData<{ document: Document; draft: DocumentDraft | null }>(['document', id])
        // A draft created in another tab remains separate from the restored published version.
        applyServer({ document: saved, draft: cached?.draft ?? null }, true)
        returnToReading()
        void client.invalidateQueries({ queryKey: ['documents'] })
        void client.invalidateQueries({ queryKey: ['document', id] })
        onSaved(saved)
        push('success', t('history.restored'))
      } catch (error) {
        setState('clean')
        throw error
      } finally {
        barrier.current = null
      }
    })
    writes.current = operation.catch(() => {})
    await operation
  }

  const startSplit = (event: React.PointerEvent<HTMLDivElement>) => {
    event.currentTarget.setPointerCapture(event.pointerId)
    dragging.current = true
  }

  const moveSplit = (event: React.PointerEvent<HTMLDivElement>) => {
    if (!dragging.current) return
    const rect = panes.current?.getBoundingClientRect()
    if (!rect) return
    const at = ((event.clientX - rect.left) / rect.width) * 100
    setSplit(Math.min(80, Math.max(20, Math.round(at))))
  }

  const endSplit = () => {
    if (!dragging.current) return
    dragging.current = false
    try {
      localStorage.setItem(SPLIT_KEY, String(split))
    } catch {
      // A browser that refuses storage still gets the split for this session.
    }
  }

  const chooseMode = (next: DocMode) => setMode(next)

  const chooseLayout = (next: 'source' | 'split' | 'preview') => {
    setWidePreview(next === 'preview')
    setSourceOnly(next === 'source')
  }

  useEffect(() => {
    if (!widePreview && sourceFocus.current?.isConnected) {
      sourceFocus.current.focus({ preventScroll: true })
      sourceFocus.current = null
    }
  }, [widePreview])

  const leaveEditing = useCallback(async () => {
    if (barrier.current || state === 'conflict') return
    window.clearTimeout(draftTimer.current)
    if (!await writeDraft() || dirty.current) return
    returnToReading()
  }, [state, writeDraft, returnToReading])

  const saveAndLeave = async () => {
    if (barrier.current || state === 'conflict') return
    window.clearTimeout(draftTimer.current)
    if (await writeDraft() && !dirty.current) navigation.discard()
  }

  // Escape leaves editing, in the direction a way out should point: out. What it leaves behind is
  // the draft, which is what Exit editing does with the same gesture.
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && ownsShortcut(event)) void leaveEditing()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [ownsShortcut, leaveEditing])

  // Reading shows the page as it is stored; the editor and its preview show what is being written.
  // Three rooms, two copies of the text, and which one is on screen is the mode.
  //
  // Everything below is computed before the loading and error branches on purpose: the notice band's
  // answer is a hook, and a hook after an early return is a hook that runs on some renders and not
  // others. `shown` and `stored` read the query defensively for the same reason — while the page is
  // loading there is no row yet, and that state says nothing about running it.
  const published = page.data?.document ?? null
  const draft = page.data?.draft ?? null
  // Whether this reader may write the page, as the server answered it. A public page is somebody
  // else's to write, and the difference is a whole room rather than a disabled button: there is one
  // text, and a second one being typed into it would be a second page.
  const writable = !readOnly && (published?.canEdit ?? false)
  useEffect(() => {
    if (variant === 'page' && writable && !reading) titleField.current?.focus({ preventScroll: true })
    if (reading && wasEditing.current) articleTitle.current?.focus({ preventScroll: true })
    wasEditing.current = writable && !reading
  }, [id, variant, writable, reading])
  const canChangeAudience = !reading && writable && published?.groupId === null && published.ownerId === user?.id
  const groupName = published?.groupId ? space?.groups.find((group) => group.id === published.groupId)?.name : undefined
  const audience = published?.groupId
    ? groupName ? t('docs.audienceGroupNamed', { name: groupName }) : t('docs.audienceGroup')
    : t(published?.visibility === 'public' ? 'docs.audienceDeployment' : 'docs.audienceOwner')

  const setVisibility = async (next: DocumentVisibility) => {
    if (!published || !canChangeAudience || barrier.current || conflicted.current || changingVisibility || next === published.visibility) return
    setChangingVisibility(true)
    setVisibilityProblem('')
    try {
      window.clearTimeout(draftTimer.current)
      if (!await writeDraft()) throw new Error(t('docs.failed'))
      const { document: saved } = await api.updateDocument(id, {
        visibility: next,
        expectedVersion: published.version,
      })
      client.setQueryData<{ document: Document; draft: DocumentDraft | null }>(['document', id], (held) => {
        applied.current = { id, version: saved.version, draftSeq: held?.draft?.seq ?? 0, draftUpdatedAt: held?.draft?.updatedAt }
        return { document: saved, draft: held?.draft ?? null }
      })
      void client.invalidateQueries({ queryKey: ['documents'] })
    } catch (error) {
      setVisibilityProblem(errorText(error))
    } finally {
      setChangingVisibility(false)
    }
  }
  const unpublished = published?.published === false
  const canAbandonNew = unpublished && published.ownerId === user?.id
  const readingDraft = reading && unpublished && draft !== null
  const shown = reading
    ? readingDraft
      ? (draft?.body ?? '')
      : (published?.body ?? '')
    : preview
  // The copy on screen, and the digest that goes with it. Consent is about a body, so the digest has to
  // belong to the text the reader is looking at — not to a draft they cannot see, which would let one
  // body's answer run another.
  const stored = reading ? (readingDraft ? draft : published) : (draft ?? published)
  const authoring = !reading && stored !== null && shown !== stored.body

  // What this body needs the browser to do, and whether it may do it. Both are decided here rather
  // than in the pane, because the answer is a row in the notice band above the document — and a row
  // that scrolls with the text it is about is a row that ends up mixed into it.
  const needs = useMemo(() => (format === 'html' ? inspectMarkup(shown) : null), [format, shown])
  const wantsFrame = needs !== null && needsFrame(needs)
  const account = user?.id ?? ''
  const allowed = allowedBy(account, id)
  const digest = stored?.bodySha256 ?? ''
  // A space that was trusted runs its pages without asking — that is the preference, and it is
  // read every render so turning it off in the space menu takes effect on the next one.
  // Three standing answers can let a document run: this text, this writer's documents, or this
  // place's. All are the server's, and all are the reader's to revoke.
  const documentTrust = useDocumentTrust(user?.id)
  const writer = published?.ownerId ?? ''
  const decision = decideRun({
    wantsFrame,
    authoring,
    trustedDocument: documentTrust.trustsDocument(published?.id, digest),
    trustedWriter: documentTrust.trustsWriter(writer),
    trustedSpace: documentTrust.trustsSpace(published?.groupId),
    allowed,
    digest,
    declined: declinedBody(account, id),
    askAgain,
  })
  const running = decision.running
  const askOpen = decision.ask
  // Three answers, each remembered where it belongs: this body (a session), this space (a
  // preference), or this page for now (a decline, which the row above can reopen).
  const answerRun = async (choice: 'once' | 'always' | 'never', scope: RunScope = 'document') => {
    try {
      if (choice === 'always') {
        if (scope === 'document') await documentTrust.setTrustAsync('document', id, true)
        else if (scope === 'writer' && writer) await documentTrust.setTrustAsync('user', writer, true)
        else if (scope === 'space' && published?.groupId)
          await documentTrust.setTrustAsync('group', published.groupId, true)
        else if (scope === 'space' && writer)
          await documentTrust.setTrustAsync('user', writer, true)
      }
      if (choice !== 'never' && digest) allow(account, id, digest)
      if (choice === 'never' && digest) declineBody(account, id, digest)
      setAskAgain(false)
      bump((count) => count + 1)
    } catch {
      bump((count) => count + 1)
    }
  }
  const revokeTrust = async (type: 'document' | 'user' | 'group', principal: string) => {
    try {
      await documentTrust.setTrustAsync(type, principal, false)
      revokeAllowed(account, id)
      if (digest) declineBody(account, id, digest)
      setAskAgain(false)
      bump((count) => count + 1)
    } catch {
      bump((count) => count + 1)
    }
  }
  // A body of this page was allowed, but not this one: the row says so rather than pretending to be
  // the first time.
  const changed = !running && allowed.length > 0 && !allowed.includes(digest)
  // A handler is code, so it is disclosed as code. Styling is not, and saying "runs code" about a
  // page that only wanted its own colours would be a warning about nothing.
  const offer =
    decision.offer && needs !== null
      ? needs.script || needs.handler
        ? changed
          ? t('docs.scriptsChanged')
          : t('docs.scriptsNotice')
        : t('docs.stylesNotice')
      : null

  if (page.isPending) return <div className="wb-doc wb-document-editor" ref={attachRoot} aria-busy="true"><p role="status">{t('docs.loading')}</p></div>
  if (!page.data) {
    return (
      <div className="wb-doc wb-document-editor" ref={attachRoot}>
        <p className="wb-doc-missing" role="alert">{errorText(page.error)}</p>
        <Button onClick={() => void page.refetch()}>{t('docs.reload')}</Button>
      </div>
    )
  }

  const showingDraft = readingDraft || (!reading && hasDraft)
  const lastSavedAt = showingDraft ? draftAt : unpublished ? '' : page.data.document.updatedAt
  const stampKey = showingDraft ? 'docs.savedAt' : 'docs.publishedAt'

  // Avoid rendering the document title twice when the body already starts with it.
  const titled = shown.split('\n').find((line) => line.trim() !== '')
  const heading = titled ? /^#\s+(.*)$/.exec(titled.trim()) : null
  const speaksForItself =
    format === 'markdown' && heading !== null && heading[1].trim() === (reading ? (readingDraft ? draft?.title : published?.title) ?? '' : title).trim()

  // A markdown page and an HTML page are the same column of text read two ways, so there is one
  // rendering and two rooms to put it in.
  const content = (
    <Suspense fallback={null}>
      {format === 'html' ? (
        <HtmlPane
          text={shown}
          running={running}
          onFailure={setAskFailure}
        />
      ) : (
        <Markdown text={shown} />
      )}
    </Suspense>
  )

  const readingTitle = (readingDraft ? draft?.title : published?.title) || t('docs.untitled')
  const article = <article className="wb-doc-reading-text" data-self-titled={speaksForItself || undefined}>
    <header className="wb-document-article-head">
      <h1 ref={reading ? articleTitle : undefined} tabIndex={reading ? -1 : undefined} className="wb-doc-read-title">{reading ? readingTitle : title || t('docs.untitled')}</h1>
      {reading && lastSavedAt ? <time dateTime={lastSavedAt} title={dateTime(lastSavedAt)}>{t(stampKey, { when: relative(lastSavedAt) })}</time> : null}
    </header>
    {shown ? content : reading && (!unpublished || readingDraft) ? <p className="wb-pane-empty">{t('docs.emptyDocumentBody')}</p> : null}
  </article>
  const head = (
    <header ref={headerElement} className="wb-doc-head wb-document-editor wb-document-pagehead" data-mode={reading ? 'read' : 'edit'}>
      <div className="wb-document-identity">
        <span className="wb-doc-kind" title={t(format === 'html' ? 'docs.formatHtml' : 'docs.formatMarkdown')}>
          {format === 'html' ? <CodeIcon size={17} /> : <NotePenIcon size={17} />}
        </span>
        {reading ? readOnly && variant === 'page' ? <span className="wb-document-location">{t('docs.title')}</span> : space && showOpenDocument ? (
          <Link className="wb-document-location" to={variant === 'page' && directoryHref ? directoryHref : space.href(variant === 'panel' ? `/doc/${encodeURIComponent(id)}` : '/doc')}>
            {t(variant === 'panel' ? 'docs.openDocument' : 'docs.title')}{variant === 'panel' ? <ArrowUpRightIcon size={13} /> : null}
          </Link>
        ) : null : (
          <input ref={titleField} className="wb-doc-title wb-resource-title" value={title} disabled={barrier.current === 'reload'}
            placeholder={t('docs.untitled')} aria-label={t('docs.titleLabel')} spellCheck={false}
            onChange={(event) => onTitle(event.target.value)} />
        )}
      </div>
      <div className="wb-document-actions">
        {writable && reading ? <Button size="sm" variant="primary" icon={<NotePenIcon size={15} />} onClick={() => chooseMode('edit')}>
          {t(hasDraft ? 'docs.reviewDraft' : 'docs.modeEdit')}
        </Button> : null}
        {writable && !reading ? <>
          <Button size="sm" variant="ghost" disabled={state === 'saving' || state === 'conflict'} onClick={() => void leaveEditing()}>
            {t(hasDraft ? 'docs.quitEditing' : 'docs.backToReading')}
          </Button>
          <Button size="sm" variant="primary" onClick={() => void publish()}
            disabled={!hasDraft || state === 'saving' || state === 'conflict' || needsReview}
            title={t(hasDraft ? 'docs.publishHint' : 'docs.publishNothing')}>
            {t(barrier.current === 'publish' ? 'docs.saving' : publicationFailed && state === 'failed' ? 'docs.retryPublish' : 'docs.publish')}
          </Button>
        </> : null}
        <Menu label={t('docs.documentMenu')} items={[
          ...(space ? [{
            label: t('workbench.copyLink'), icon: <ShareIcon size={15} />, onSelect: async () => {
              const url = new URL(space.href(`/doc/${encodeURIComponent(id)}`), window.location.origin)
              if (variant === 'page') url.hash = window.location.hash
              const copied = await copyText(url.href)
              push(copied ? 'success' : 'error', t(copied ? 'workbench.copied' : 'workbench.copyLinkFailed'))
            },
          }] : []),
          { label: t(readOnly ? 'docs.visibility' : 'docs.settings'), icon: <SettingsIcon size={15} />, onSelect: () => setSettingsOpen(true) },
          ...(published?.canEdit && !unpublished ? [{ label: t('history.title'), icon: <ClockIcon size={15} />, onSelect: () => setHistoryOpen(true) }] : []),
          ...(reading ? [{ label: t('docs.copySource'), icon: <CopyIcon size={15} />, onSelect: async () => {
            const copied = await copyText(shown)
            push(copied ? 'success' : 'error', t(copied ? 'workbench.copied' : 'docs.copySourceFailed'))
          } }] : []),
          ...(wantsFrame ? [{ label: t('docs.trustSettings'), onSelect: () => setTrustOpen(true) }] : []),
        ]} />
      </div>
    </header>
  )

  return (
    <>
      {headSlot ? createPortal(head, headSlot) : null}
      <div className="wb-doc wb-document-editor" data-variant={variant} data-reading-phone={readOnly || undefined} ref={attachRoot}>
        {headSlot ? null : head}
        {!reading ? <div className="wb-document-toolbar">
          <div className="wb-document-views" role="group" aria-label={t('docs.views')}>
            <button type="button" aria-pressed={!twoUp && !widePreview} onClick={() => chooseLayout('source')}>{t('docs.viewSource')}</button>
            {roomForTwo ? <button type="button" aria-pressed={twoUp} onClick={() => chooseLayout('split')}>{t('docs.viewSplit')}</button> : null}
            <button type="button" aria-pressed={widePreview} onClick={() => chooseLayout('preview')}>{t('docs.viewPreview')}</button>
          </div>
          <div className="wb-doc-draft-actions">
            <span className="wb-doc-state" data-state={state} title={lastSavedAt ? dateTime(lastSavedAt) : undefined} role="status">
              {state === 'saving'
                ? t(barrier.current === 'publish' ? 'docs.saving' : 'docs.loading')
                : state === 'conflict'
                ? t('docs.conflict')
                : state === 'failed'
                  ? t(publicationFailed ? 'docs.publishFailed' : 'docs.failed')
                  : draftWriting ? t('docs.savingDraft') : unsaved
                    ? t('docs.unsaved')
                    : !showingDraft && unpublished
                      ? t('docs.noPublishedContent')
                      : lastSavedAt
                        ? t(showingDraft ? 'docs.draftSavedAt' : stampKey, { when: relative(lastSavedAt) })
                        : showingDraft ? t('docs.draft') : ''}
            </span>
            {writable && (hasDraft || canAbandonNew) ? <Button size="sm" variant="ghost" disabled={state === 'saving' || draftWriting} onClick={() => openDraftDialog('discard')}>
              {t(hasDraft ? 'docs.discardDraft' : 'docs.abandonCreation')}
            </Button> : null}
          </div>
        </div> : null}
        <Modal open={settingsOpen} size="sm" title={t(readOnly ? 'docs.visibility' : 'docs.documentSettings')}
          onClose={() => { setSettingsOpen(false); setVisibilityProblem('') }}>
          {readOnly ? <p className="wb-document-audience">{audience}</p> : canChangeAudience ? <Field label={t('docs.visibility')} error={visibilityProblem}>
            <Select value={page.data.document.visibility} disabled={changingVisibility || state === 'conflict' || state === 'saving'}
              onChange={(event) => void setVisibility(event.target.value === 'public' ? 'public' : 'private')}>
              <option value="private">{t('docs.audienceOwner')}</option>
              <option value="public">{t('docs.audienceDeployment')}</option>
            </Select>
          </Field> : <dl className="wb-document-audience">
            <dt>{t('docs.visibility')}</dt><dd>{audience}</dd>
          </dl>}
        </Modal>
        {historyOpen && published?.canEdit ? <VersionHistory<DocumentVersionSummary, DocumentVersion> key={`${account}:${id}`}
          kind="document" id={id} currentVersion={published.version}
          canRestore={writable && state !== 'saving'} blockedByDraft={Boolean(draft || hasDraft || unsaved || state === 'conflict')}
          titleOf={(item) => item.title} listVersions={(before) => api.documentVersions(id, before)}
          getVersion={(revision) => api.documentVersion(id, revision)} onClose={() => setHistoryOpen(false)}
          onRefresh={() => page.refetch()} onRestore={restoreVersion}
          sourceLabel="history.source" source={(item) => item.body}
          renderPreview={(item) => item.body.trim() ? (
            item.format === 'html' ? <HistoricalHtmlPreview key={`${item.version}:${published.groupId ?? ''}`}
              version={item.version} body={item.body} groupId={published.groupId ?? ''} /> : <Markdown text={item.body} charts={false} />
          ) : <p>{t('history.emptyContent')}</p>}
        /> : null}

      {/* The pane's notice band: everything the application has to say about this page, above the
          page and outside its scroller. A row here does not move with the text, does not sit inside
          the document, and reads as a state — which is what makes it distinguishable from what the
          page itself drew. */}
      <div className="wb-doc-notice">
        {variant === 'page' && readOnly && initialEdit && published?.canEdit ? <MobileEditNotice /> : null}
        {!readOnly && state === 'conflict' ? (
          <button type="button" className="btn btn-ghost" onClick={() => openDraftDialog('reload')}>
            {t('docs.reload')}
          </button>
        ) : null}
        {!reading && needsReview && state !== 'conflict' ? <div className="wb-doc-unpublished">
          <span role="status">{t('docs.draftNeedsReview')}</span>
          <Button size="sm" variant="ghost" disabled={draftWriting || state === 'saving'} onClick={() => void leaveEditing()}>
            {t('docs.viewPublished')}
          </Button>
          <Button size="sm" disabled={draftWriting || state === 'saving'} onClick={() => setReviewedVersion(draftWriteVersion())}>
            {t('docs.reviewedDraft')}
          </Button>
        </div> : null}

        {reading && (unpublished || writable && hasDraft) ? <div className="wb-doc-unpublished">
          <span>{t(readingDraft ? 'docs.neverPublished' : unpublished ? 'docs.noPublishedContent' : 'docs.savedDraftNotice')}</span>
          {writable && (hasDraft || canAbandonNew) ? <Button size="sm" variant="ghost" disabled={state === 'saving' || draftWriting} onClick={() => openDraftDialog('discard')}>
            {t(hasDraft ? 'docs.discardDraft' : 'docs.abandonCreation')}
          </Button> : null}
        </div> : null}
        {/* Reading somebody else's page says nothing: the actions that are missing are the sentence,
            and a band announcing their absence read as a fault rather than as a state. */}
        {/* A page running because its writer is trusted says so, and says how to stop: a standing
            answer somebody gave weeks ago should not be invisible from the page it applies to. */}
        {page.isError ? <p role="alert">{errorText(page.error)} <Button onClick={() => void page.refetch()}>{t('docs.reload')}</Button></p> : null}
        {!reading && state === 'failed' ? <div className="wb-document-write-error" role="alert">
          <span>{problem || t('docs.failed')}</span>
          {!publicationFailed ? <Button size="sm" loading={draftWriting} onClick={() => void writeDraft()}>{t('docs.retryDraft')}</Button> : null}
        </div> : null}
        {decision.reason === 'writer' ? (
          <p className="wb-doc-offer" data-trust="writer">
            <span>{t('docs.trustedWriterRunning')}</span>
            <button type="button" disabled={documentTrust.pending} onClick={() => void revokeTrust('user', writer)}>
              {t('docs.trustedWriterStop')}
            </button>
          </p>
        ) : null}
        {offer ? (
          <p className="wb-doc-offer">
            <span>{offer}</span>
            <button
              type="button"
              disabled={digest === ''}
              onClick={() => {
                setAskAgain(true)
                bump((count) => count + 1)
              }}
            >
              {t('docs.scriptsRun')}
            </button>
          </p>
        ) : null}

        {/* Two of these lines are the server's — the code, the sentence, the refused paths — and two
            are the page's: the name it gave the control, and the question it built. The page's are
            marked as its own, because a report that mixes evidence with a description is one a model
            believes whole. */}
        {askFailure ? (
          <div className="wb-doc-askfail" role="status">
            <span className="wb-doc-askfail-text">
              {askFailure.label
                ? t('docs.askFailedAt', { label: askFailure.label, code: askFailure.code })
                : t('docs.askFailed', { code: askFailure.code })}
            </span>
            <button
              type="button"
              onClick={() =>
                void copyText(
                  t('docs.askFailureMessage', {
                    page: id,
                    detail: [
                      askFailure.label ? t('docs.askFailureAt', { label: askFailure.label }) : '',
                      `${askFailure.code}: ${askFailure.message}`,
                      ...Object.entries(askFailure.fields).map(([at, why]) => `${at}: ${why}`),
                      askFailure.query
                        ? t('docs.askFailureQuery', { query: askFailure.query })
                        : '',
                    ]
                      .filter(Boolean)
                      .join('\n'),
                  }),
                )
              }
            >
              {t('docs.askFailedCopy')}
            </button>
            <button
              type="button"
              className="wb-doc-askfail-close"
              aria-label={t('docs.askFailedDismiss')}
              onClick={() => setAskFailure(null)}
            >
              ×
            </button>
          </div>
        ) : null}
      </div>

      {reading ? (
        <div
          className="wb-doc-reading"
          data-format={format}
        >
          {article}
        </div>
      ) : (
        <div
          className="wb-doc-panes"
          ref={panes}
          data-solo={!twoUp && !widePreview ? true : undefined}
          style={{ gridTemplateColumns: twoUp ? `${split}fr 5px ${100 - split}fr` : '1fr' }}
        >
          <div className="wb-document-source" hidden={widePreview} onFocusCapture={(event) => { sourceFocus.current = event.target }}>
            <Suspense fallback={<div className="wb-doc-editor" />}>
              {barrier.current === 'reload' ? <p role="status">{t('docs.loading')}</p> : <SourceEditor
                value={text.current}
                onChange={onBody}
                theme={choice}
                label={format === 'html' ? t('docs.bodyLabelHtml') : t('docs.bodyLabel')}
                format={format}
              />}
            </Suspense>
          </div>
          {twoUp ? (
            <div
              className="wb-doc-split"
              role="separator"
              aria-orientation="vertical"
              aria-label={t('docs.split')}
              aria-valuenow={split}
              aria-valuemin={20}
              aria-valuemax={80}
              tabIndex={0}
              onKeyDown={(event) => {
                if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return
                event.preventDefault()
                const next = Math.min(80, Math.max(20, split + (event.key === 'ArrowLeft' ? -5 : 5)))
                setSplit(next)
                try { localStorage.setItem(SPLIT_KEY, String(next)) } catch {}
              }}
              onPointerDown={startSplit}
              onPointerMove={moveSplit}
              onPointerUp={endSplit}
              onPointerCancel={endSplit}
            />
          ) : null}
          <div className="wb-doc-preview-wrap" hidden={!twoUp && !widePreview}>
            {twoUp || widePreview ? <div className="wb-doc-preview" data-format={format}>{article}</div> : null}
          </div>
        </div>
      )}

      <RunDocumentDialog
        open={askOpen && !(historyOpen && published?.canEdit)}
        key={`${account}:${id}:${digest}`}
        pending={documentTrust.pending}
        error={documentTrust.error ? errorText(documentTrust.error) : undefined}
        scripts={needs !== null && (needs.script || needs.handler)}
        changed={changed}
        onRunOnce={() => answerRun('once')}
        onRunAlways={(scope) => answerRun('always', scope)}
        onDecline={() => answerRun('never')}
      />

      <Modal
        open={trustOpen}
        onClose={() => { if (!documentTrust.pending) setTrustOpen(false) }}
        size="sm"
        title={t('docs.trustSettings')}
      >
        {documentTrust.error ? <p role="alert">{errorText(documentTrust.error)} <Button onClick={() => void documentTrust.retry()}>{t('docs.reload')}</Button></p> : null}
        {documentTrust.loading ? <p role="status">{t('docs.loading')}</p> : (
          ([
            { type: 'document' as const, id, label: t('docs.scopeDocument') },
            { type: 'user' as const, id: writer, label: t('docs.scopeWriter') },
            { type: published?.groupId ? 'group' as const : 'user' as const, id: published?.groupId || writer, label: t('docs.scopeSpace') },
          ]).map((scope) => <p key={scope.label}>
            <span>{scope.label}</span>{' '}
            <Button variant="secondary" disabled={!documentTrust.hasTrust(scope.type, scope.id) || documentTrust.pending} onClick={() => void revokeTrust(scope.type, scope.id)}>{t('docs.trustedWriterStop')}</Button>
          </p>)
        )}
      </Modal>
      <Modal
        open={!readOnly && reviewedVersion !== null}
        busy={draftWriting}
        onClose={() => { if (!draftWriting) setReviewedVersion(null) }}
        size="sm"
        title={t('docs.reviewedDraft')}
        description={t('docs.reviewedDraftHint')}
        footer={<>
          <Button disabled={draftWriting} onClick={() => setReviewedVersion(null)}>{t('common.cancel')}</Button>
          <Button variant="primary" loading={draftWriting} disabled={state === 'conflict'} onClick={async () => {
            if (!reviewedVersion) return
            window.clearTimeout(draftTimer.current)
            await writeDraft(reviewedVersion)
            setReviewedVersion(null)
          }}>{t('docs.confirmReviewedDraft')}</Button>
        </>}
      />
      <Modal
        open={!readOnly && askingReload}
        onClose={closeDraftDialog}
        size="sm"
        title={t('docs.conflict')}
        description={t('docs.reloadDescription')}
        footer={<>
          <Button variant="secondary" disabled={state === 'saving'} onClick={closeDraftDialog}>{t('common.cancel')}</Button>
          <Button disabled={state === 'saving'} onClick={() => void reload(true)}>{t('docs.useServerDraft')}</Button>
          <Button variant="danger" disabled={state === 'saving' || discardChanged} onClick={() => void reload(false)}>{t('docs.usePublished')}</Button>
        </>}
      >{discardProblem || problem ? <p role="alert">{discardProblem || problem}</p> : null}</Modal>
      <Modal
        open={!readOnly && navigation.blocker.state === 'blocked'}
        onClose={navigation.cancel}
        title={t('docs.unsavedTitle')}
        description={t('docs.unsavedDescription')}
        footer={<>
          <Button variant="secondary" onClick={navigation.cancel}>{t('common.cancel')}</Button>
          <Button disabled={state === 'saving' || state === 'conflict'} onClick={() => void saveAndLeave()}>{t('common.saveChanges')}</Button>
        </>}
      >{problem ? <p role="alert">{problem}</p> : null}</Modal>
      <Modal
        open={!readOnly && askingDiscard}
        onClose={closeDraftDialog}
        busy={state === 'saving'}
        size="sm"
        title={t(hasDraft ? 'docs.discardTitle' : 'docs.abandonCreationTitle')}
        footer={
          <>
            <Button variant="secondary" disabled={state === 'saving'} onClick={closeDraftDialog}>
              {t('common.cancel')}
            </Button>
            <Button variant="danger" loading={state === 'saving'} disabled={discardChanged} onClick={() => void discard()}>
              {t(hasDraft ? 'docs.confirmDiscard' : 'docs.abandonCreation')}
            </Button>
          </>
        }
      >
        <p className="doc-delete-text">{t(canAbandonNew ? 'docs.discardFirstDraftBody' : unpublished ? 'docs.discardPersonalDraftBody' : 'docs.discardBody')}</p>
        {discardProblem ? <p role="alert">{discardProblem}</p> : null}
      </Modal>

    </div>
    </>
  )
}

// The split that was last used, or half: a first visit should look like the picture on the tin
// rather than like somebody else's preference.
function storedSplit(): number {
  try {
    const stored = Number(localStorage.getItem(SPLIT_KEY))
    if (Number.isFinite(stored) && stored >= 20 && stored <= 80) return Math.round(stored)
  } catch {
    // Storage refused: half is a fine answer.
  }
  return 50
}
