import { useEffect, useRef } from 'react'
import type { DocumentFormat } from '@console/types'
import * as monaco from 'monaco-editor/editor/editor.api'
// Two languages, registered by name: a page is markdown or html, and the package's "all languages"
// entry pulls every grammar in the world. Whatever a page is not costs nothing at run time, and
// both grammars together are smaller than the editor around them.
import 'monaco-editor/languages/definitions/html/register'
import 'monaco-editor/languages/definitions/markdown/register'
import editorWorker from 'monaco-editor/editor/editor.worker?worker'

// The editor runs its layout and its tokenising in a worker, and this is where it is told which
// one: monaco asks the page for it rather than shipping a fixed path, so bundling it is the
// page's job.
(self as unknown as { MonacoEnvironment: monaco.Environment }).MonacoEnvironment = {
  getWorker: () => new editorWorker(),
}

// The editor's own backgrounds are not this app's: `vs-dark` is #1e1e1e against a page that is
// nearly black, so the pane reads as a lighter strip beside its own preview. One theme per choice,
// painted from the same custom properties everything else uses.
function paintTheme(choice: 'light' | 'dark') {
  // A custom property is three numbers ("247 247 248") and monaco's colour registry only takes
  // `#rrggbb`: handing it `rgb(…)` throws, and a throw here means no editor at all.
  const raw = getComputedStyle(document.documentElement)
    .getPropertyValue('--surface-primary-alt')
    .trim()
  const parts = raw.split(/\s+/).map(Number)
  const background =
    parts.length === 3 && parts.every((n) => Number.isFinite(n))
      ? '#' + parts.map((n) => n.toString(16).padStart(2, '0')).join('')
      : choice === 'dark'
        ? '#18181b'
        : '#fafafa'
  monaco.editor.defineTheme(`facetivo-${choice}`, {
    base: choice === 'dark' ? 'vs-dark' : 'vs',
    inherit: true,
    rules: [],
    colors: { 'editor.background': background, 'editorGutter.background': background },
  })
  monaco.editor.setTheme(`facetivo-${choice}`)
}

// The editor, not the page: what it is given is text and what it reports is text, so the document
// component does not know which editor is drawing it — or, since a page has a format, in which
// language it is being tokenised.
export default function SourceEditor({
  value,
  onChange,
  theme,
  label,
  format,
}: {
  value: string
  onChange: (next: string) => void
  theme: 'light' | 'dark'
  label: string
  format: DocumentFormat
}) {
  const host = useRef<HTMLDivElement>(null)
  const editor = useRef<monaco.editor.IStandaloneCodeEditor | null>(null)
  // The editor is created once, so the callback it calls has to be the current one rather than the
  // one that existed at creation time.
  const report = useRef(onChange)
  report.current = onChange
  // A change this component made itself, on its way in or out of the editor. `setValue` fires the
  // same event a keystroke does, and a page that reported it back would call a discarded draft an
  // edit and write it again a second later.
  const ours = useRef(false)

  useEffect(() => {
    const element = host.current
    if (!element) return
    paintTheme(theme)
    const created = monaco.editor.create(element, {
      value,
      language: format,
      theme: `facetivo-${theme}`,
      ariaLabel: label,
      // The panes resize when the window does, and the sidebar when it collapses.
      automaticLayout: true,
      minimap: { enabled: false },
      // A page is prose with fences in it, or markup with attributes in it, and an editor that
      // closes a brace or a quote for you turns pasted text into different text. Nothing completes
      // itself here.
      autoClosingBrackets: 'never',
      autoClosingQuotes: 'never',
      autoSurround: 'never',
      folding: true,
      lineNumbers: 'on',
      wordWrap: 'on',
      scrollBeyondLastLine: false,
      renderLineHighlight: 'none',
      overviewRulerLanes: 0,
      fontSize: 13,
      lineHeight: 22,
      padding: { top: 16, bottom: 24 },
    })
    editor.current = created
    const subscription = created.onDidChangeModelContent(() => {
      if (ours.current) return
      report.current(created.getValue())
    })
    return () => {
      subscription.dispose()
      created.dispose()
      editor.current = null
    }
    // Created once per mount. A document is keyed by its slug, so a new page is a new editor.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // A change from outside — a discard, a reload after a conflict, or a run editing the page —
  // replaces the text without reporting it back, or the page would save what it had just loaded.
  //
  // It is applied as an *edit* rather than as `setValue`, and that is the whole difference Ctrl+Z
  // cares about: `setValue` clears the undo stack, so a page rewritten while somebody was reading
  // it would be a page they could not rewind. One edit of the whole document is one undo.
  useEffect(() => {
    const instance = editor.current
    const model = instance?.getModel()
    if (!instance || !model || model.getValue() === value) return
    ours.current = true
    instance.executeEdits('external', [{ range: model.getFullModelRange(), text: value }])
    // The event is dispatched inside the call, but a flag that survives one turn of the loop is
    // cheaper than betting on it.
    queueMicrotask(() => {
      ours.current = false
    })
  }, [value])

  // Declaring a page the other format re-tokenises the same text: nothing is converted, so nothing
  // can be lost by trying it.
  useEffect(() => {
    const model = editor.current?.getModel()
    if (model) monaco.editor.setModelLanguage(model, format)
  }, [format])

  useEffect(() => {
    paintTheme(theme)
  }, [theme])

  return <div className="wb-doc-editor" ref={host} />
}
