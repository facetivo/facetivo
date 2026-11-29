import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, workbenchApi as api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { createPortal } from 'react-dom'
import type { Document, DocumentDraft, DocumentFormat, DocumentVisibility } from '@console/types'
import { useUnsavedNavigation } from '../../pages/shell/Pane'
import { useSpaceOrNull } from '../../state/space'
import {
  CodeIcon,
  EyeIcon,
  EyeOffIcon,
  MaximizeIcon,
  MinimizeIcon,
  NotePenIcon,
} from '@console/components/icons'
import Markdown from '../Markdown'
import { useTheme } from '@console/state/theme'
import { useAuth } from '@console/state/auth'
import { Button, Modal } from '@console/components/ui'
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

type SaveState = 'clean' | 'saving' | 'conflict' | 'failed'

// Two rooms, one text. Editing is a workspace — a source pane beside the page as it is being
// written, which is the preview: it is the same page, drawn, so there is nothing to switch to.
// Reading looks at what was published, and is reached only by giving up the edit: a page somebody
// is still working on is not a page to read. Which room a page opens in is not a preference: it is
// where you are right now, and a page opens in the room a reader asked for by clicking it.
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
  headSlot,
  variant = 'page',
}: {
  // The page's identity: a URL carries this, not the name it is called by, because a name only
  // means something inside one tree.
  id: string
  onSaved: (doc: Document) => void
  // Where the tree this page sits in lives, on a phone: the page is the screen there, and the way
  // back to the list is a step back rather than a drawer over the text. Absent in a panel, which
  // already has a parent surface behind it.
  // The row this page's title belongs to: the page hands out a slot at the head of its content, and
  // the editor writes its title, its save state and its actions into it. Absent where the editor is
  // the whole surface, and it then draws the row itself.
  headSlot?: HTMLElement | null
  // Where the page is being shown, not what it is: `page` is the whole window, `panel` is the
  // column beside a conversation. It changes the chrome's padding and nothing else — how many
  // surfaces fit is measured, because a panel can be dragged and maximized.
  variant?: 'page' | 'panel'
}) {
  const { t, relative, dateTime, errorText } = useI18n()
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
  // The name is what a conversation calls the page, so it is the page's own to change — and the one
  // field a clash is expected on, because a person typed it.
  const [renaming, setRenaming] = useState(false)
  const [nameDraft, setNameDraft] = useState('')
  const [nameProblem, setNameProblem] = useState('')
  // How the body is read. It is decided when the page is made and never afterwards: the same
  // characters read as markdown and read as html are two different pages, and switching between
  // them is not a conversion.
  const [format, setFormat] = useState<DocumentFormat>('markdown')
  // The text the editor holds, and the text the preview draws. They are apart because a keystroke
  // must not re-render a page: parsing the whole document — fences and charts included — on every
  // character is work that starves the editor itself and, at speed, scrambles what it receives.
  const text = useRef('')
  const [preview, setPreview] = useState('')
  const [version, setVersion] = useState(0)
  const baseVersion = useRef(0)
  const recoveryKey = `facetivo.docDraft.${encodeURIComponent(user?.id ?? '')}.${encodeURIComponent(id)}`
  const [state, setState] = useState<SaveState>('clean')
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
  const draftTimer = useRef(0)
  // What the editor holds, kept where a cleanup can still read it. Leaving the page is a cancel:
  // the timer that would have written the last paragraph is thrown away with the component, so the
  // paragraph has to be written on the way out or it is gone.
  const latest = useRef({ title: '', body: '' })
  const dirty = useRef(false)
  const [unsaved, setUnsaved] = useState(false)
  const navigation = useUnsavedNavigation(unsaved || state === 'saving')
  const writes = useRef<Promise<unknown>>(Promise.resolve())
  const writeEpoch = useRef(0)
  const barrier = useRef<'publish' | 'reload' | null>(null)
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
  const [mode, setMode] = useState<DocMode>('read')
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
  const reading = mode === 'read' || page.data?.document.canEdit === false
  // The preview beside the source is the page; widening it is a way of reading that page, not a
  // third room. Which is why the control for it sits in the preview's own corner.
  const [widePreview, setWidePreview] = useState(false)
  const [sourceOnly, setSourceOnly] = useState(false)
  const [readSource, setReadSource] = useState(false)
  const sourcePane = useRef<HTMLDivElement>(null)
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
  const applied = useRef<{ id: string; version: number; draftSeq: number } | null>(null)

  // A callback ref, not an effect: the first render is the loading shell, and a `useEffect` would
  // have attached the watcher to a node that is replaced the moment the page arrives — leaving the
  // layout stuck on whatever it guessed. Whichever `<main>` is on screen is watched.
  const attachRoot = useCallback((node: HTMLElement | null) => {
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
    const seen = applied.current
    // Nothing moved. Versions and seqs only go up, so an answer that is older than what is on
    // screen is a poll that started before the write it would undo.
    if (seen && seen.id === loaded.id && loaded.version === seen.version && draftSeq === seen.draftSeq) {
      return
    }
    if (seen && seen.id === loaded.id && (
      loaded.version < seen.version ||
      (loaded.version === seen.version && draftSeq > 0 && draftSeq < seen.draftSeq)
    )) return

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
    applied.current = { id: loaded.id, version: loaded.version, draftSeq }
    setTitle(shown.title)
    setPreview(shown.body)
    text.current = shown.body
    setFormat(loaded.format)
    setVersion(loaded.version)
    setState('clean')
    setProblem('')
    setHasDraft(Boolean(unfinished))
    setDraftAt(unfinished?.updatedAt ?? '')
    latest.current = { title: shown.title, body: shown.body }
    dirty.current = false
    setUnsaved(false)
    baseVersion.current = loaded.version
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
            setState(recovered.version === loaded.version ? 'failed' : 'conflict')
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
      if (value) sessionStorage.setItem(recoveryKey, JSON.stringify({ ...latest.current, version: baseVersion.current }))
      else sessionStorage.removeItem(recoveryKey)
    } catch {
      // When storage is unavailable, the leave guard warns about unsaved changes.
    }
  }, [recoveryKey])

  const writeDraft = useCallback((): Promise<boolean> => {
    const epoch = writeEpoch.current
    const write = writes.current.then(async () => {
      if (epoch !== writeEpoch.current || barrier.current || conflicted.current || !dirty.current) return !dirty.current
      const sent = { ...latest.current }
      pendingWrites.current += 1
      try {
        const { draft: saved } = await api.saveDraft(id, sent)
        if (latest.current.title === sent.title && latest.current.body === sent.body) markDirty(false)
        setDraftAt(saved.updatedAt)
        setHasDraft(true)
        await client.cancelQueries({ queryKey: ['document', id] })
        const cached = client.getQueryData<{ document: Document; draft: DocumentDraft | null }>(['document', id])
        const changedElsewhere = saved.baseVersion !== baseVersion.current || Boolean(cached && cached.document.version !== baseVersion.current)
        if (cached) {
          applied.current = { id, version: baseVersion.current, draftSeq: saved.seq }
          client.setQueryData(['document', id], { ...cached, draft: saved })
        }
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
        setState('failed')
        setProblem(errorText(error))
        return false
      } finally {
        pendingWrites.current -= 1
      }
    })
    writes.current = write
    return write
  }, [client, errorText, id, markDirty, user?.id])

  const queueDraft = useCallback(() => {
    markDirty(true)
    window.clearTimeout(draftTimer.current)
    if (!barrier.current && !conflicted.current) draftTimer.current = window.setTimeout(() => void writeDraft(), DRAFT_MS)
  }, [markDirty, writeDraft])

  useEffect(() => () => {
    window.clearTimeout(draftTimer.current)
    window.clearTimeout(previewTimer.current)
    void writes.current.then(async () => {
      if (dirty.current) await api.saveDraft(id, { ...latest.current })
    }).catch(() => {})
  }, [id])

  // Renaming is its own request: it is not the text, so it neither publishes a draft nor waits for
  // one. A clash comes back as the field's own problem rather than as a failed save, because the
  // person is still holding the box that caused it.
  const commitName = async () => {
    if (!published || !renaming || barrier.current) return
    const chosen = nameDraft.trim().toLowerCase()
    setRenaming(false)
    if (chosen === '' || chosen === published.slug) return
    try {
      const { document: saved } = await api.updateDocument(id, {
        slug: chosen,
        expectedVersion: published.version,
      })
      const held = client.getQueryData<{ document: Document; draft: DocumentDraft | null }>(['document', id])
      applied.current = { id, version: saved.version, draftSeq: held?.draft?.seq ?? 0 }
      baseVersion.current = saved.version
      setVersion(saved.version)
      client.setQueryData(['document', id], { document: saved, draft: held?.draft ?? null })
      setNameProblem('')
      void client.invalidateQueries({ queryKey: ['documents'] })
    } catch (error) {
      setNameProblem(
        error instanceof ApiError && error.status === 409 ? t('docs.nameTaken') : t('docs.nameBad'),
      )
    }
  }

  const publish = useCallback(async () => {
    if (!hasDraft || barrier.current || state === 'conflict') return
    barrier.current = 'publish'
    writeEpoch.current += 1
    window.clearTimeout(draftTimer.current)
    const sent = { ...latest.current }
    setState('saving')
    const operation = writes.current.then(async () => {
      try {
        const { document: saved } = await api.updateDocument(id, { ...sent, expectedVersion: version })
        await client.cancelQueries({ queryKey: ['document', id] })
        baseVersion.current = saved.version
        setVersion(saved.version)
        const unchanged = latest.current.title === sent.title && latest.current.body === sent.body
        if (unchanged) {
          latest.current = { title: saved.title, body: saved.body }
          text.current = saved.body
          setTitle(saved.title)
          setPreview(saved.body)
        }
        markDirty(!unchanged)
        applied.current = { id, version: saved.version, draftSeq: 0 }
        client.setQueryData(['document', id], { document: saved, draft: null })
        void client.invalidateQueries({ queryKey: ['documents'] })
        setState('clean')
        setProblem('')
        setHasDraft(!unchanged)
        setDraftAt('')
        onSaved(saved)
        return true
      } catch (error) {
        markDirty(true)
        setHasDraft(true)
        setState(error instanceof ApiError && error.status === 409 ? 'conflict' : 'failed')
        setProblem(errorText(error))
        return false
      } finally {
        barrier.current = null
      }
    })
    writes.current = operation
    if (await operation && dirty.current) queueDraft()
  }, [client, errorText, hasDraft, onSaved, id, version, state, markDirty, queueDraft])

  // The keyboard is where the hand already is: nobody writing a page reaches for a mouse to save
  // one. It works in both rooms, because a draft can outlive the switch.
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.defaultPrevented || event.target instanceof Element && event.target.closest('[role="dialog"]')) return
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 's') {
        event.preventDefault()
        void publish()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [publish])

  const onBody = (next: string) => {
    if (barrier.current === 'reload') return
    text.current = next
    latest.current.body = next
    setHasDraft(true)
    window.clearTimeout(previewTimer.current)
    previewTimer.current = window.setTimeout(() => setPreview(next), PREVIEW_MS)
    queueDraft()
  }

  const onTitle = (next: string) => {
    setTitle(next)
    latest.current.title = next
    setHasDraft(true)
    queueDraft()
  }

  const applyServer = (fresh: { document: Document; draft: DocumentDraft | null }, useDraft: boolean) => {
    const held = useDraft ? fresh.draft : null
    const shown = held ?? fresh.document
    window.clearTimeout(previewTimer.current)
    applied.current = { id, version: fresh.document.version, draftSeq: fresh.draft?.seq ?? 0 }
    latest.current = { title: shown.title, body: shown.body }
    text.current = shown.body
    setTitle(shown.title)
    setPreview(shown.body)
    baseVersion.current = fresh.document.version
    setVersion(fresh.document.version)
    setFormat(fresh.document.format)
    setHasDraft(Boolean(held))
    setDraftAt(held?.updatedAt ?? '')
    markDirty(false)
    setState('clean')
    setProblem('')
    client.setQueryData(['document', id], fresh)
  }

  const reload = async (useDraft: boolean) => {
    if (barrier.current) return
    barrier.current = 'reload'
    writeEpoch.current += 1
    window.clearTimeout(draftTimer.current)
    setState('saving')
    const operation = writes.current.then(async () => {
      try {
        if (!useDraft) await api.discardDraft(id)
        const fresh = await api.getDocument(id)
        applyServer(fresh, useDraft)
        setAskingDiscard(false)
        setAskingReload(false)
        return true
      } catch (error) {
        markDirty(true)
        setState('failed')
        setProblem(errorText(error))
        return false
      } finally {
        barrier.current = null
      }
    })
    writes.current = operation
    await operation
  }

  const discard = () => reload(false)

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

  const togglePreview = () => {
    if (!widePreview) {
      const focused = document.activeElement
      if (focused instanceof HTMLElement && sourcePane.current?.contains(focused)) sourceFocus.current = focused
    }
    setWidePreview((wide) => !wide)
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
    setMode('read')
  }, [state, writeDraft])

  const saveAndLeave = async () => {
    if (barrier.current || state === 'conflict') return
    window.clearTimeout(draftTimer.current)
    if (await writeDraft() && !dirty.current) navigation.discard()
  }

  // Escape leaves editing, in the direction a way out should point: out. What it leaves behind is
  // the draft, which is what Exit editing does with the same gesture.
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || event.defaultPrevented || event.target instanceof Element && event.target.closest('[role="dialog"]')) return
      if (mode === 'edit') void leaveEditing()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [mode, leaveEditing])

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
  const writable = published?.canEdit ?? false
  // Who may read it is its owner's decision, for the same reason a link is.
  const mine = published !== null && user !== null && published.ownerId === user.id

  // Flipping it is one field of the same row, saved the same way: against the version this pane
  // read, so a page somebody else has edited in the meantime is a conflict rather than an overwrite.
  const setVisibility = async (next: DocumentVisibility) => {
    if (!published || barrier.current) return
    try {
      const { document: saved } = await api.updateDocument(id, {
        visibility: next,
        expectedVersion: published.version,
      })
      baseVersion.current = saved.version
      setVersion(saved.version)
      applied.current = { id, version: saved.version, draftSeq: page.data?.draft?.seq ?? 0 }
      client.setQueryData(['document', id], {
        document: saved,
        draft: page.data?.draft ?? null,
      })
      void client.invalidateQueries({ queryKey: ['documents'] })
      setState('clean')
    } catch (error) {
      setState('failed')
      setProblem(error instanceof Error ? error.message : String(error))
    }
  }
  // A page that was never published has no published body, so reading it would show an empty room and
  // offer nothing to run — which is not a reading of anything. The draft is what exists; the band says
  // so, because the alternative is a page that looks published and is not.
  const unpublished = reading && published !== null && published.body === '' && draft !== null
  const shown = reading
    ? unpublished
      ? (draft?.body ?? '')
      : (published?.body ?? '')
    : preview
  // The copy on screen, and the digest that goes with it. Consent is about a body, so the digest has to
  // belong to the text the reader is looking at — not to a draft they cannot see, which would let one
  // body's answer run another.
  const stored = reading ? (unpublished ? draft : published) : (draft ?? published)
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

  if (page.isPending) return <main className="wb-doc wb-document-editor" ref={attachRoot} aria-busy="true"><p role="status">{t('docs.loading')}</p></main>
  if (!page.data) {
    return (
      <main className="wb-doc wb-document-editor" ref={attachRoot}>
        <p className="wb-doc-missing" role="alert">{errorText(page.error)}</p>
        <Button onClick={() => void page.refetch()}>{t('docs.reload')}</Button>
      </main>
    )
  }

  // The time belongs to whatever is on screen: the draft while it is being written, the published
  // page while it is being read. Whether that copy is published is not written in words — the
  // Publish button appearing is the whole statement, and a word beside a time is a word nobody
  // reads twice.
  const lastSavedAt = unpublished
    ? (draft?.updatedAt ?? page.data.document.updatedAt)
    : !reading && hasDraft
      ? draftAt
      : page.data.document.updatedAt
  // And the time says what it is a time *of*: only a draft is saved, a page is published. The
  // reading room's timestamp called "saved" would be the draft's word for a page whose draft the
  // reader never saw — and an editor with nothing typed into it yet has nothing saved either.
  const showingDraft = unpublished || (!reading && hasDraft)
  const stampKey = showingDraft ? 'docs.savedAt' : 'docs.publishedAt'

  // A page that begins with its own title does not need the header to say it again. The check is
  // literal — the first thing written is a `# ` heading whose text is the title — because guessing
  // any further would sometimes drop a header that was the only title there was.
  const titled = shown.split('\n').find((line) => line.trim() !== '')
  const heading = titled ? /^#\s+(.*)$/.exec(titled.trim()) : null
  const speaksForItself =
    format === 'markdown' && heading !== null && heading[1].trim() === (reading ? (unpublished ? draft?.title : published?.title) ?? '' : title).trim()

  // A markdown page and an HTML page are the same column of text read two ways, so there is one
  // rendering and two rooms to put it in.
  const content = (
    <Suspense fallback={null}>
      {format === 'html' ? (
        <HtmlPane
          text={shown}
          wanted={wantsFrame}
          running={running}
          onFailure={setAskFailure}
        />
      ) : (
        <Markdown text={shown} />
      )}
    </Suspense>
  )

  const head = (
      <header className="wb-doc-head wb-document-editor wb-document-pagehead" data-mode={reading ? 'read' : 'edit'}>
        <div className="wb-document-identity">
          {/* What the page is, first: a page read as markup is a different kind of page, and the
            icon that says which is the one the tree uses — at the size of the title it belongs to,
            not at the size of the timestamp beside it. */}
        <span
          className="wb-doc-kind"
          title={format === 'html' ? t('docs.formatHtml') : t('docs.formatMarkdown')}
        >
          {format === 'html' ? <CodeIcon size={17} /> : <NotePenIcon size={17} />}
        </span>
  
        {reading ? (
          <h1 className="wb-doc-read-title">{(unpublished ? draft?.title : published?.title) || t('docs.untitled')}</h1>
        ) : (
          <input
            className="wb-doc-title"
            value={title}
            disabled={barrier.current === 'reload'}
            placeholder={t('docs.untitled')}
            aria-label={t('docs.titleLabel')}
            spellCheck={false}
            onChange={(event) => onTitle(event.target.value)}
          />
        )}
        {mine && published ? (
          renaming ? (
            <input
              className="wb-doc-name-input"
              // eslint-disable-next-line jsx-a11y/no-autofocus
              autoFocus
              value={nameDraft}
              aria-label={t('docs.nameLabel')}
              spellCheck={false}
              onChange={(event) => setNameDraft(event.target.value)}
              onBlur={() => void commitName()}
              onKeyDown={(event) => {
                if (event.key === 'Enter') return void commitName()
                if (event.key === 'Escape') {
                  event.preventDefault()
                  event.stopPropagation()
                  setRenaming(false)
                  setNameProblem('')
                }
              }}
            />
          ) : (
            <button
              type="button"
              className="wb-doc-name"
              title={nameProblem || t('docs.nameHint')}
              data-problem={nameProblem ? 'true' : undefined}
              onClick={() => {
                setNameDraft(published.slug)
                setNameProblem('')
                setRenaming(true)
              }}
            >
              #{nameProblem ? nameProblem : published.slug}
            </button>
          )
        ) : published ? <span className="wb-doc-name">#{published.slug}</span> : null}
        <span className="wb-doc-state" data-state={state} title={state === 'failed' ? problem || t('docs.failed') : lastSavedAt ? dateTime(lastSavedAt) : undefined} role="status">
          {state === 'saving'
            ? t('docs.saving')
            : state === 'conflict'
            ? t('docs.conflict')
            : state === 'failed'
              ? (problem || t('docs.failed'))
              : unsaved
                ? t('docs.unsaved')
                : lastSavedAt
                  ? t(stampKey, { when: relative(lastSavedAt) })
                  : showingDraft ? t('docs.draft') : ''}
        </span>
        </div>
  
        <div className="wb-document-actions">
          <div className="wb-document-views" role="group" aria-label={t('docs.views')}>
            {reading ? <>
              <button type="button" aria-pressed={!readSource} onClick={() => setReadSource(false)}><EyeIcon size={13} />{t('docs.viewRead')}</button>
              <button type="button" aria-pressed={readSource} onClick={() => setReadSource(true)}><CodeIcon size={13} />{t('docs.viewSource')}</button>
            </> : <>
              <button type="button" aria-pressed={!twoUp && !widePreview} onClick={() => chooseLayout('source')}>{t('docs.viewSource')}</button>
              {roomForTwo ? <button type="button" aria-pressed={twoUp} onClick={() => chooseLayout('split')}>{t('docs.viewSplit')}</button> : null}
              <button type="button" aria-pressed={widePreview} onClick={() => chooseLayout('preview')}>{t('docs.viewPreview')}</button>
            </>}
          </div>
        {state === 'conflict' ? (
          <button type="button" className="btn btn-ghost" onClick={() => setAskingReload(true)}>
            {t('docs.reload')}
          </button>
        ) : null}
  
        {/* Stepping out of the editor keeps the draft; it only stops being the thing in front of
            you. It is a way out rather than a way to throw work away, so it stands beside the way to
            throw work away and says something different: one keeps what you typed, the other
            deletes it. Without either, the reading room would be reachable only by publishing,
            which would make "let me look at the published page" a decision about the draft. */}
        {!writable || reading ? null : (
          <button
            type="button"
            className="wb-doc-quit"
            onClick={() => void leaveEditing()}
            title={t('docs.quitHint')}
          >
            {t('docs.quitEditing')}
          </button>
        )}
  
        {!writable || reading ? null : (
          <button
            type="button"
            className="wb-doc-discard"
            onClick={() => setAskingDiscard(true)}
            disabled={!hasDraft || state === 'saving'}
            title={t('docs.discardHint')}
          >
            {t('docs.discardDraft')}
          </button>
        )}
  
        {/* Into the editor, from the room that shows what was published. The way back is Exit editing,
            because leaving an editor is not the same act as entering one. A reader who cannot write
            has nowhere to be taken: the page opens in the reading room and that is the only room it
            has. */}
        {writable && reading ? (
          <button
            type="button"
            className="wb-doc-mode"
            onClick={() => chooseMode('edit')}
            title={t('docs.editHint')}
          >
            <NotePenIcon size={13} />
            {t('docs.modeEdit')}
          </button>
        ) : null}
  
        {/* Publishing is the last thing in the row and the only filled button in it: it is the one
            action that changes the page everybody else reads, and the row ends where the hand does.
            An editor with no publish button in it would answer "can I publish this?" with silence;
            a disabled one answers "not yet". A page somebody else wrote has none of it: there is
            nothing here for this reader to publish. */}
        {!writable || (reading && !hasDraft) ? null : (
          <button
            type="button"
            className="wb-doc-save"
            onClick={() => void publish()}
            disabled={!hasDraft || state === 'saving' || state === 'conflict'}
            title={hasDraft ? t('docs.publishHint') : t('docs.publishNothing')}
          >
            {state === 'saving' ? t('docs.saving') : t('docs.publish')}
          </button>
        )}
        </div>
      </header>
  )

  return (
    <>
      {headSlot ? createPortal(head, headSlot) : null}
      <main className="wb-doc wb-document-editor" data-variant={variant} ref={attachRoot}>
        {headSlot ? null : head}
        <dl className="wb-document-properties" aria-label={t('docs.properties')}>
          <div><dt>{t('docs.format')}</dt><dd>{format === 'html' ? t('docs.formatHtml') : t('docs.formatMarkdown')}</dd></div>
          <div><dt>{t('docs.visibility')}</dt><dd>
            {published?.groupId ? (space?.groups.find((group) => group.id === published.groupId)?.name || t('docs.scopeSpace')) : published ? (
              mine && reading ? <button type="button" className="wb-doc-share" data-public={published.visibility === 'public'}
                aria-pressed={published.visibility === 'public'} aria-label={t('docs.visibility')}
                title={published.visibility === 'public' ? t('docs.visibilityPublicHint') : t('docs.visibilityPrivateHint')}
                onClick={() => void setVisibility(published.visibility === 'public' ? 'private' : 'public')}>
                {published.visibility === 'public' ? <EyeIcon size={13} /> : <EyeOffIcon size={13} />}
                {published.visibility === 'public' ? t('docs.public') : t('docs.private')}
              </button> : <span>{published.visibility === 'public' ? t('docs.public') : t('docs.private')}</span>
            ) : null}
          </dd></div>
          <div><dt>{t('docs.scopeDocument')}</dt><dd>{writable ? t('docs.permissionEdit') : t('docs.permissionRead')}</dd></div>
          {wantsFrame ? <div><dt>{t('docs.trustSettings')}</dt><dd><button type="button" aria-label={t('docs.trustSettings')} onClick={() => setTrustOpen(true)}>{t('common.edit')}</button></dd></div> : null}
        </dl>

      {/* The pane's notice band: everything the application has to say about this page, above the
          page and outside its scroller. A row here does not move with the text, does not sit inside
          the document, and reads as a state — which is what makes it distinguishable from what the
          page itself drew. */}
      <div className="wb-doc-notice">
        {unpublished ? (
          <p className="wb-doc-unpublished">{t('docs.neverPublished')}</p>
        ) : null}
        {/* Reading somebody else's page says nothing: the actions that are missing are the sentence,
            and a band announcing their absence read as a fault rather than as a state. */}
        {/* A page running because its writer is trusted says so, and says how to stop: a standing
            answer somebody gave weeks ago should not be invisible from the page it applies to. */}
        {page.isError ? <p role="alert">{errorText(page.error)} <Button onClick={() => void page.refetch()}>{t('docs.reload')}</Button></p> : null}
        {state === 'failed' ? <Button onClick={() => void writeDraft()}>{t('common.saveChanges')}</Button> : null}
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
          data-self-titled={speaksForItself || undefined}
        >
          {readSource ? <pre className="wb-document-read-source" tabIndex={0} aria-label={t('docs.viewSource')}><code>{shown}</code></pre> : <div className="wb-doc-reading-text">{content}</div>}
        </div>
      ) : (
        <div
          className="wb-doc-panes"
          ref={panes}
          data-solo={!twoUp && !widePreview ? true : undefined}
          style={{ gridTemplateColumns: twoUp ? `${split}fr 5px ${100 - split}fr` : '1fr' }}
        >
          <div className="wb-document-source" hidden={widePreview} ref={sourcePane} onFocusCapture={(event) => { sourceFocus.current = event.target }}>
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
          {/* The page as it is being written, with the one control that belongs to it: how much of
              the window it gets. In a column too narrow for two panes the source is the whole box,
              and the same control opens the preview over it — a corner is the only place a control
              for a region can live without becoming part of the toolbar. */}
          <div className="wb-doc-preview-wrap" data-solo={!twoUp && !widePreview || undefined}>
            {variant === 'page' ? <button
              type="button"
              className="wb-doc-zoom"
              onClick={togglePreview}
              aria-pressed={widePreview}
              aria-label={widePreview ? t('docs.previewRestore') : t('docs.previewFull')}
              title={widePreview ? t('docs.previewRestore') : t('docs.previewFull')}
            >
              {widePreview ? <MinimizeIcon size={13} /> : <MaximizeIcon size={13} />}
            </button> : null}
            {twoUp || widePreview ? <div className="wb-doc-preview">{content}</div> : null}
          </div>
        </div>
      )}

      <RunDocumentDialog
        open={askOpen}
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
        open={askingReload}
        onClose={() => { if (!barrier.current) setAskingReload(false) }}
        size="sm"
        title={t('docs.conflict')}
        description={t('docs.reloadDescription')}
        footer={<>
          <Button variant="secondary" disabled={state === 'saving'} onClick={() => setAskingReload(false)}>{t('common.cancel')}</Button>
          <Button disabled={state === 'saving'} onClick={() => void reload(true)}>{t('docs.useServerDraft')}</Button>
          <Button variant="danger" disabled={state === 'saving'} onClick={() => void reload(false)}>{t('docs.usePublished')}</Button>
        </>}
      >{problem ? <p role="alert">{problem}</p> : null}</Modal>
      <Modal
        open={navigation.blocker.state === 'blocked'}
        onClose={navigation.cancel}
        title={t('docs.unsavedTitle')}
        description={t('docs.unsavedDescription')}
        footer={<>
          <Button variant="secondary" onClick={navigation.cancel}>{t('common.cancel')}</Button>
          <Button disabled={state === 'saving' || state === 'conflict'} onClick={() => void saveAndLeave()}>{t('common.saveChanges')}</Button>
        </>}
      >{problem ? <p role="alert">{problem}</p> : null}</Modal>
      <Modal
        open={askingDiscard}
        onClose={() => { if (!barrier.current) setAskingDiscard(false) }}
        size="sm"
        title={t('docs.discardTitle')}
        footer={
          <>
            <Button variant="secondary" disabled={state === 'saving'} onClick={() => setAskingDiscard(false)}>
              {t('common.cancel')}
            </Button>
            <Button variant="danger" loading={state === 'saving'} onClick={() => void discard()}>
              {t('docs.confirmDiscard')}
            </Button>
          </>
        }
      >
        <p className="doc-delete-text">{t('docs.discardBody')}</p>
        {problem ? <p role="alert">{problem}</p> : null}
      </Modal>

    </main>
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
