import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import type { Document, DocumentFormat } from '@console/types'
import { CodeIcon, MaximizeIcon, NotePenIcon } from '@console/components/icons'
import Markdown from '../Markdown'
import { useTheme } from '@console/state/theme'
import { copyText } from '../../clipboard'
import { allow, allowedBy } from './runConsent'
import { inspectMarkup, needsFrame } from './inspectMarkup'
import type { AskFailure } from './ScriptedDocument'

// The editor is a dependency the size of a small application, and it is only needed on this page.
const SourceEditor = lazy(() => import('./SourceEditor'))

// Reading a page as HTML means parsing it, and a parser is its own dependency. A markdown page
// never asks for it, so it arrives with the first page declared as markup. The pane comes with it:
// what to do with markup — and whether to run it — is that pane's business, not the editor's.
const HtmlPane = lazy(() => import('./HtmlPane'))

type SaveState = 'clean' | 'saving' | 'conflict' | 'failed'

// Three rooms, one text. Editing is a workspace — a source pane, a preview, a seam to drag.
// Preview looks at what is being written, full width. Reading looks at what was published, and is
// reached only by giving up the edit: a page somebody is still working on is not a page to read.
// Which room a page opens in is not a preference: it is where you are right now, and a page opens
// in the room a reader asked for by clicking it.
type DocMode = 'edit' | 'preview' | 'read'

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
  slug,
  onSaved,
  variant = 'page',
}: {
  slug: string
  onSaved: (doc: Document) => void
  // Where the page is being shown, not what it is: `page` is the whole window, `panel` is the
  // column beside a conversation. It changes the chrome's padding and nothing else — how many
  // surfaces fit is measured, because a panel can be dragged and maximized.
  variant?: 'page' | 'panel'
}) {
  const { t, relative, dateTime } = useI18n()
  const { choice } = useTheme()
  const client = useQueryClient()
  // Polled rather than pushed: a page can be written from somewhere else — a run editing it, another
  // tab — and a pane that shows a copy of what the page was when it was opened is a pane that lies.
  // The day this is too much traffic, this line becomes an event stream and nothing else changes.
  const page = useQuery({
    queryKey: ['document', slug],
    queryFn: () => api.getDocument(slug),
    refetchInterval: 3000,
  })

  const [title, setTitle] = useState('')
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
  const [state, setState] = useState<SaveState>('clean')
  const [problem, setProblem] = useState('')
  // A draft is a real row on the server, written while somebody types and deleted when they
  // publish. What is on screen is not what the page says until then — a page nobody should see
  // changing does not change under them while its author is halfway through a sentence.
  const [hasDraft, setHasDraft] = useState(false)
  // When the copy on screen was last written. "Draft" as a word says nothing a person cannot see
  // from the two buttons beside it; the time says the one thing they came to the header to find out.
  const [draftAt, setDraftAt] = useState('')
  // Discarding is the one action here that cannot be undone, so the button asks once.
  const [discarding, setDiscarding] = useState(false)
  const draftTimer = useRef(0)
  // What the editor holds, kept where a cleanup can still read it. Leaving the page is a cancel:
  // the timer that would have written the last paragraph is thrown away with the component, so the
  // paragraph has to be written on the way out or it is gone.
  const latest = useRef({ title: '', body: '' })
  const dirty = useRef(false)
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
  const reading = mode === 'read'
  const previewing = mode === 'preview'
  // Both of the wider rooms drop the source pane; they differ in which copy of the page they show.
  const roomy = reading || previewing
  const panes = useRef<HTMLDivElement>(null)
  const watch = useRef<ResizeObserver | null>(null)
  const dragging = useRef(false)
  // Two surfaces need two readable columns. Below this the editor gets the whole box and the
  // preview is one click away, which is the only honest layout for a 480px column — and a column
  // that has been dragged wider gets the split back on its own.
  const [roomForTwo, setRoomForTwo] = useState(true)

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
    const draftSeq = page.data?.draft?.seq ?? 0
    const seen = applied.current
    // Nothing moved. Versions and seqs only go up, so an answer that is older than what is on
    // screen is a poll that started before the write it would undo.
    if (seen && seen.id === loaded.id && loaded.version === seen.version && draftSeq === seen.draftSeq) {
      return
    }
    if (seen && seen.id === loaded.id && loaded.version < seen.version) return

    // Somebody is typing this page and it changed underneath them. Their text is not thrown away
    // and the newer text is not hidden either: it is a conflict, which has a way out in each
    // direction. (The server arbitrates the writes; this is about what the pane shows.)
    if (seen && seen.id === loaded.id && dirty.current) {
      applied.current = { id: loaded.id, version: loaded.version, draftSeq }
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
  }, [page.data])

  const writeDraft = useCallback(async () => {
    const sent = { ...latest.current }
    try {
      const { draft } = await api.saveDraft(slug, sent)
      // Only clean if nothing was typed while the write was in flight; otherwise the next timer
      // still has work and leaving the page still has something to flush.
      if (latest.current.title === sent.title && latest.current.body === sent.body) {
        dirty.current = false
      }
      setDraftAt(draft.updatedAt)
      setHasDraft(true)
      // What was just written is what the reader wrote, so its stored digest is allowed: without
      // this the page they are looking at would stop, three seconds after they typed, because the
      // round trip turned their own edit into "this page has changed".
      if (draft.bodySha256) allow(slug, draft.bodySha256)
    } catch (error) {
      setState('failed')
      setProblem(error instanceof Error ? error.message : String(error))
    }
  }, [slug])

  const queueDraft = useCallback(() => {
    dirty.current = true
    window.clearTimeout(draftTimer.current)
    draftTimer.current = window.setTimeout(() => void writeDraft(), DRAFT_MS)
  }, [writeDraft])

  // Leaving the page is not a reason to lose the last sentence: the pending write is sent on the
  // way out, without waiting for an answer nobody is left to read.
  useEffect(
    () => () => {
      window.clearTimeout(draftTimer.current)
      window.clearTimeout(previewTimer.current)
      if (!dirty.current) return
      dirty.current = false
      void api.saveDraft(slug, latest.current).catch(() => {})
    },
    [slug],
  )

  // Publishing is the only thing that changes the page: it writes the body and drops the draft in
  // the same request, so a page cannot be published and still look unpublished to its own author.
  const publish = useCallback(async () => {
    if (!hasDraft) return
    // A write that is still on its way would land after the publish and put the draft back.
    window.clearTimeout(draftTimer.current)
    dirty.current = false
    const { title: nextTitle, body } = latest.current
    setState('saving')
    try {
      const { document: saved } = await api.updateDocument(slug, {
        title: nextTitle,
        body,
        expectedVersion: version,
      })
      setVersion(saved.version)
      latest.current = { title: saved.title, body: saved.body }
      client.setQueryData(['document', slug], { document: saved, draft: null })
      // The tree shows titles, so a rename is the list's business too.
      void client.invalidateQueries({ queryKey: ['documents'] })
      setState('clean')
      setHasDraft(false)
      setDraftAt('')
      onSaved(saved)
    } catch (error) {
      if (error instanceof ApiError && error.status === 409) {
        setState('conflict')
        return
      }
      setState('failed')
      setProblem(error instanceof Error ? error.message : String(error))
    }
  }, [client, hasDraft, onSaved, slug, version])

  // The keyboard is where the hand already is: nobody writing a page reaches for a mouse to save
  // one. It works in both rooms, because a draft can outlive the switch.
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 's') {
        event.preventDefault()
        void publish()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [publish])

  const onBody = (next: string) => {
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

  // Throwing the draft away is the other half of having one: publishing is a decision, and so is
  // deciding the paragraph was not worth keeping. It is asked twice, because a draft is the only
  // copy of what was just typed.
  const discard = async () => {
    if (!discarding) {
      setDiscarding(true)
      window.setTimeout(() => setDiscarding(false), 4000)
      return
    }
    window.clearTimeout(draftTimer.current)
    dirty.current = false
    setDiscarding(false)
    await api.discardDraft(slug)
    const fresh = await api.getDocument(slug)
    client.setQueryData(['document', slug], fresh)
    setTitle(fresh.document.title)
    setPreview(fresh.document.body)
    text.current = fresh.document.body
    latest.current = { title: fresh.document.title, body: fresh.document.body }
    setHasDraft(false)
    setDraftAt('')
    setState('clean')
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

  // Escape leaves editing, in the direction a way out should point: out. From the editor it goes to
  // the preview of what is being written; from there, to what is published.
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return
      if (mode === 'edit') chooseMode('preview')
      else if (mode === 'preview') chooseMode('read')
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [mode])

  const reload = async () => {
    const fresh = await api.getDocument(slug)
    client.setQueryData(['document', slug], fresh)
    setState('clean')
  }

  // Giving up the edit is not throwing it away: what was typed is kept as the draft, and the page
  // goes back to being what was published. It is the only way to the reading room, because a page
  // somebody is halfway through is not a page to read.
  const leaveEditing = async () => {
    if (dirty.current) {
      window.clearTimeout(draftTimer.current)
      dirty.current = false
      await api.saveDraft(slug, latest.current).catch(() => {})
    }
    chooseMode('read')
  }

  // Reading shows the page as it is stored; the editor and its preview show what is being written.
  // Three rooms, two copies of the text, and which one is on screen is the mode.
  //
  // Everything below is computed before the loading and error branches on purpose: the notice band's
  // answer is a hook, and a hook after an early return is a hook that runs on some renders and not
  // others. `shown` and `stored` read the query defensively for the same reason — while the page is
  // loading there is no row yet, and that state says nothing about running it.
  const published = page.data?.document ?? null
  const draft = page.data?.draft ?? null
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
  const allowed = allowedBy(slug)
  const digest = stored?.bodySha256 ?? ''
  const running = wantsFrame && (authoring || (digest !== '' && allowed.includes(digest)))
  // A body of this page was allowed, but not this one: the row says so rather than pretending to be
  // the first time.
  const changed = !running && allowed.length > 0 && !allowed.includes(digest)
  // A handler is code, so it is disclosed as code. Styling is not, and saying "runs code" about a
  // page that only wanted its own colours would be a warning about nothing.
  const offer =
    wantsFrame && !running
      ? needs.script || needs.handler
        ? changed
          ? t('docs.scriptsChanged')
          : t('docs.scriptsNotice')
        : t('docs.stylesNotice')
      : null

  if (page.isPending) return <main className="wb-doc" ref={attachRoot} />
  if (page.isError) {
    return (
      <main className="wb-doc" ref={attachRoot}>
        <p className="wb-doc-missing">{t('docs.missing')}</p>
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

  // A page that begins with its own title does not need the header to say it again. The check is
  // literal — the first thing written is a `# ` heading whose text is the title — because guessing
  // any further would sometimes drop a header that was the only title there was.
  const titled = shown.split('\n').find((line) => line.trim() !== '')
  const heading = titled ? /^#\s+(.*)$/.exec(titled.trim()) : null
  const speaksForItself =
    format === 'markdown' && heading !== null && heading[1].trim() === title.trim()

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

  return (
    <main className="wb-doc" data-variant={variant} ref={attachRoot}>
      <header className="wb-doc-head" data-mode={mode}>
        {roomy ? (
          <h1 className="wb-doc-read-title">{title || t('docs.untitled')}</h1>
        ) : (
          <input
            className="wb-doc-title"
            value={title}
            placeholder={t('docs.untitled')}
            aria-label={t('docs.titleLabel')}
            spellCheck={false}
            onChange={(event) => onTitle(event.target.value)}
          />
        )}

        {/* What the page is, then when it was last written. Both are facts about the text on
            screen, so they sit together at the end of the row: the format as the icon the tree
            already uses, because a chip spelling out "Markdown" spends 70px on nothing. */}
        <span
          className="wb-doc-kind"
          title={format === 'html' ? t('docs.formatHtml') : t('docs.formatMarkdown')}
        >
          {format === 'html' ? <CodeIcon size={14} /> : <NotePenIcon size={14} />}
        </span>
        <span className="wb-doc-state" data-state={state} title={dateTime(lastSavedAt)}>
          {state === 'conflict'
            ? t('docs.conflict')
            : state === 'failed'
              ? (problem || t('docs.failed'))
              : lastSavedAt
                ? t('docs.savedAt', { when: relative(lastSavedAt) })
                : ''}
        </span>

        {state === 'conflict' ? (
          <button type="button" className="btn btn-ghost" onClick={() => void reload()}>
            {t('docs.reload')}
          </button>
        ) : null}

        {/* The row is the same in every room: the actions that exist do not appear and disappear as
            somebody types. An editor with no publish button in it is an editor that answers "can I
            publish this?" with silence; a disabled one answers "not yet". */}
        {reading && !hasDraft ? null : (
          <button
            type="button"
            className="wb-doc-save"
            onClick={() => void publish()}
            disabled={!hasDraft || state === 'saving'}
            title={hasDraft ? t('docs.publishHint') : t('docs.publishNothing')}
          >
            {state === 'saving' ? t('docs.saving') : t('docs.publish')}
          </button>
        )}

        {reading ? null : (
          <button
            type="button"
            className="wb-doc-discard"
            onClick={() => void discard()}
            disabled={!hasDraft || state === 'saving'}
            data-confirming={discarding ? true : undefined}
            title={discarding ? t('docs.discardHint') : undefined}
          >
            {discarding ? t('docs.confirmDiscard') : t('docs.discardDraft')}
          </button>
        )}

        {/* Giving up the edit keeps the draft; it only stops being the thing in front of you.
            Without it the reading room would be reachable only by publishing, which would make
            "let me look at the published page" a decision about the draft. */}
        {reading || !roomForTwo ? null : (
          <button
            type="button"
            className="wb-doc-quit"
            onClick={() => void leaveEditing()}
            title={t('docs.quitHint')}
          >
            {t('docs.quitEditing')}
          </button>
        )}

        {/* One control in both rooms, always the last thing in the row: it says where it takes
            you, in the same place, in the same shape. A switch that changes form with its own
            state is a switch nobody can learn. */}
        <button
          type="button"
          className="wb-doc-mode"
          onClick={() => (roomy ? chooseMode('edit') : chooseMode('preview'))}
          title={roomy ? t('docs.backToEdit') : t('docs.previewHint')}
        >
          {roomy ? <NotePenIcon size={13} /> : <MaximizeIcon size={13} />}
          {roomy ? t('docs.modeEdit') : t('docs.modePreview')}
        </button>
      </header>

      {/* The pane's notice band: everything the application has to say about this page, above the
          page and outside its scroller. A row here does not move with the text, does not sit inside
          the document, and reads as a state — which is what makes it distinguishable from what the
          page itself drew. */}
      <div className="wb-doc-notice">
        {unpublished ? (
          <p className="wb-doc-unpublished">{t('docs.neverPublished')}</p>
        ) : null}
        {offer ? (
          <p className="wb-doc-offer">
            <span>{offer}</span>
            <button
              type="button"
              disabled={digest === ''}
              onClick={() => {
                if (digest === '') return
                allow(slug, digest)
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
                    page: slug,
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

      {roomy ? (
        <div
          className="wb-doc-reading"
          data-format={format}
          data-self-titled={speaksForItself || undefined}
        >
          <div className="wb-doc-reading-text">{content}</div>
        </div>
      ) : (
        <div
          className="wb-doc-panes"
          ref={panes}
          style={{ gridTemplateColumns: roomForTwo ? `${split}fr 5px ${100 - split}fr` : '1fr' }}
        >
          <Suspense fallback={<div className="wb-doc-editor" />}>
            <SourceEditor
              value={text.current}
              onChange={onBody}
              theme={choice}
              label={format === 'html' ? t('docs.bodyLabelHtml') : t('docs.bodyLabel')}
              format={format}
            />
          </Suspense>
          {roomForTwo ? (
            <div
              className="wb-doc-split"
              role="separator"
              aria-orientation="vertical"
              aria-label={t('docs.split')}
              aria-valuenow={split}
              aria-valuemin={20}
              aria-valuemax={80}
              onPointerDown={startSplit}
              onPointerMove={moveSplit}
              onPointerUp={endSplit}
              onPointerCancel={endSplit}
            />
          ) : null}
          {roomForTwo ? <div className="wb-doc-preview">{content}</div> : null}
        </div>
      )}

    </main>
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
