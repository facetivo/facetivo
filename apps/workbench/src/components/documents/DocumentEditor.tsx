import { lazy, Suspense, useCallback, useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import type { Document, DocumentFormat } from '@console/types'
import { TrashIcon } from '@console/components/icons'
import Markdown from '../Markdown'
import { useTheme } from '@console/state/theme'

// The editor is a dependency the size of a small application, and it is only needed on this page.
const SourceEditor = lazy(() => import('./SourceEditor'))

// Reading a page as HTML means parsing it, and a parser is its own dependency. A markdown page
// never asks for it, so it arrives with the first page declared as markup. The pane comes with it:
// what to do with markup — and whether to run it — is that pane's business, not the editor's.
const HtmlPane = lazy(() => import('./HtmlPane'))

type SaveState = 'clean' | 'saving' | 'conflict' | 'failed'

const SPLIT_KEY = 'facetivo.docSplit'
const AUTOSAVE_MS = 800
// How long typing has to pause before the preview catches up.
const PREVIEW_MS = 180

// One page: a title, a body, and the preview of that body.
//
// The preview is the same renderer a reply uses, on purpose. A document and a conversation that
// drew the same fence two different ways would be two products wearing one name, and the chart
// block is exactly where that difference would show.
export default function DocumentEditor({
  slug,
  onSaved,
  onDeleted,
}: {
  slug: string
  onSaved: (doc: Document) => void
  onDeleted: () => void
}) {
  const { t } = useI18n()
  const { choice } = useTheme()
  const client = useQueryClient()
  const page = useQuery({ queryKey: ['document', slug], queryFn: () => api.getDocument(slug) })

  const [title, setTitle] = useState('')
  // How the body is to be read. It is saved with the page rather than kept in the browser, because
  // it is what the text means rather than how somebody likes to look at it.
  const [format, setFormat] = useState<DocumentFormat>('markdown')
  // The same value in a ref, for the same reason the body is in one: a save runs from a timer, and
  // by then the state is not what the closure captured.
  const chosen = useRef<DocumentFormat>('markdown')
  // The text the editor holds, and the text the preview draws. They are apart because a keystroke
  // must not re-render a page: parsing the whole document — fences and charts included — on every
  // character is work that starves the editor itself and, at speed, scrambles what it receives.
  const text = useRef('')
  const [preview, setPreview] = useState('')
  const [version, setVersion] = useState(0)
  const [state, setState] = useState<SaveState>('clean')
  const [problem, setProblem] = useState('')
  const [confirming, setConfirming] = useState(false)
  // What the server last confirmed, so "is this dirty" compares against the last save rather than
  // against the last keystroke.
  const mirrored = useRef<{ title: string; body: string; format: DocumentFormat }>({
    title: '',
    body: '',
    format: 'markdown',
  })
  const previewTimer = useRef(0)
  const saveTimer = useRef(0)
  // How much of the page the editor gets. A document is read as much as it is written, and a chart
  // in a half-width preview is a chart nobody can read — so the split is the reader's to set, and
  // is remembered because it is a preference rather than a state.
  const [split, setSplit] = useState(() => storedSplit())
  const panes = useRef<HTMLDivElement>(null)
  const dragging = useRef(false)

  useEffect(() => {
    const loaded = page.data?.document
    if (!loaded) return
    setTitle(loaded.title)
    setPreview(loaded.body)
    text.current = loaded.body
    setFormat(loaded.format)
    chosen.current = loaded.format
    setVersion(loaded.version)
    setState('clean')
    setProblem('')
    mirrored.current = { title: loaded.title, body: loaded.body, format: loaded.format }
  }, [page.data])

  const save = useCallback(async () => {
    const body = text.current
    const format = chosen.current
    if (
      title === mirrored.current.title &&
      body === mirrored.current.body &&
      format === mirrored.current.format
    ) {
      return
    }
    setState('saving')
    try {
      const { document: saved } = await api.updateDocument(slug, {
        title,
        body,
        format,
        expectedVersion: version,
      })
      setVersion(saved.version)
      mirrored.current = { title: saved.title, body: saved.body, format: saved.format }
      client.setQueryData(['document', slug], { document: saved })
      // The tree shows titles and formats, so a rename or a declaration is the list's business too.
      void client.invalidateQueries({ queryKey: ['documents'] })
      setState('clean')
      onSaved(saved)
    } catch (error) {
      if (error instanceof ApiError && error.status === 409) {
        setState('conflict')
        return
      }
      setState('failed')
      setProblem(error instanceof Error ? error.message : String(error))
    }
  }, [client, onSaved, slug, title, version])

  // Typing pauses, the page saves. An explicit Save button on a page somebody is writing is a
  // button they will forget, and the version check is what makes saving without asking safe.
  const queueSave = useCallback(() => {
    if (state === 'conflict') return
    window.clearTimeout(saveTimer.current)
    saveTimer.current = window.setTimeout(() => void save(), AUTOSAVE_MS)
  }, [save, state])

  useEffect(() => () => window.clearTimeout(saveTimer.current), [])

  const onBody = (next: string) => {
    text.current = next
    window.clearTimeout(previewTimer.current)
    previewTimer.current = window.setTimeout(() => setPreview(next), PREVIEW_MS)
    queueSave()
  }

  const onTitle = (next: string) => {
    setTitle(next)
    queueSave()
  }

  // Declaring the other format re-reads the same text. Nothing is converted and nothing is thrown
  // away, so being wrong about which one a page is costs one click to say so again.
  const declare = (next: DocumentFormat) => {
    if (next === format) return
    setFormat(next)
    chosen.current = next
    queueSave()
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

  const reload = async () => {
    const { document: fresh } = await api.getDocument(slug)
    client.setQueryData(['document', slug], { document: fresh })
    setState('clean')
  }

  const remove = async () => {
    if (!confirming) {
      setConfirming(true)
      window.setTimeout(() => setConfirming(false), 4000)
      return
    }
    await api.deleteDocument(slug, version)
    void client.invalidateQueries({ queryKey: ['documents'] })
    onDeleted()
  }

  if (page.isPending) return <main className="wb-doc" />
  if (page.isError) {
    return (
      <main className="wb-doc">
        <p className="wb-doc-missing">{t('docs.missing')}</p>
      </main>
    )
  }

  return (
    <main className="wb-doc">
      <header className="wb-doc-head">
        <input
          className="wb-doc-title"
          value={title}
          placeholder={t('docs.untitled')}
          aria-label={t('docs.titleLabel')}
          spellCheck={false}
          onChange={(event) => onTitle(event.target.value)}
        />
        <div className="wb-doc-format" role="group" aria-label={t('docs.format')}>
          {(['markdown', 'html'] as const).map((option) => (
            <button
              key={option}
              type="button"
              className="wb-doc-format-btn"
              aria-pressed={format === option}
              onClick={() => declare(option)}
            >
              {option === 'html' ? t('docs.formatHtml') : t('docs.formatMarkdown')}
            </button>
          ))}
        </div>
        <span className="wb-doc-state" data-state={state}>
          {state === 'saving'
            ? t('docs.saving')
            : state === 'conflict'
              ? t('docs.conflict')
              : state === 'failed'
                ? (problem || t('docs.failed'))
                : t('docs.saved')}
        </span>
        {state === 'conflict' ? (
          <button type="button" className="btn btn-ghost" onClick={() => void reload()}>
            {t('docs.reload')}
          </button>
        ) : null}
        <button
          type="button"
          className="icon-btn"
          aria-label={confirming ? t('docs.confirmDelete') : t('docs.delete')}
          title={confirming ? t('docs.confirmDelete') : t('docs.delete')}
          data-confirming={confirming ? true : undefined}
          onClick={() => void remove()}
        >
          <TrashIcon size={14} />
        </button>
      </header>
      <div
        className="wb-doc-panes"
        ref={panes}
        style={{ gridTemplateColumns: `${split}fr 5px ${100 - split}fr` }}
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
        <div className="wb-doc-preview">
          {/* A markdown page and an HTML page are the same column of text read two ways, so the
              reading pane is one pane with two renderers rather than two panes. */}
          <Suspense fallback={null}>
            {format === 'html' ? <HtmlPane slug={slug} text={preview} /> : <Markdown text={preview} />}
          </Suspense>
        </div>
      </div>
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
