import { useEffect, useRef } from 'react'
import * as monaco from 'monaco-editor/editor/editor.api'
// One language, registered by name: the package's "all languages" entry pulls every grammar in
// the world, and a page is markdown.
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
// component does not know which editor is drawing it.
export default function MarkdownEditor({
  value,
  onChange,
  theme,
  label,
}: {
  value: string
  onChange: (next: string) => void
  theme: 'light' | 'dark'
  label: string
}) {
  const host = useRef<HTMLDivElement>(null)
  const editor = useRef<monaco.editor.IStandaloneCodeEditor | null>(null)
  // The editor is created once, so the callback it calls has to be the current one rather than the
  // one that existed at creation time.
  const report = useRef(onChange)
  report.current = onChange

  useEffect(() => {
    const element = host.current
    if (!element) return
    paintTheme(theme)
    const created = monaco.editor.create(element, {
      value,
      language: 'markdown',
      theme: `facetivo-${theme}`,
      ariaLabel: label,
      // The panes resize when the window does, and the sidebar when it collapses.
      automaticLayout: true,
      minimap: { enabled: false },
      // A page is markdown with JSON or YAML fences in it, and an editor that closes a brace for
      // you turns a pasted fence into two braces. Nothing completes itself here.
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
    const subscription = created.onDidChangeModelContent(() => report.current(created.getValue()))
    return () => {
      subscription.dispose()
      created.dispose()
      editor.current = null
    }
    // Created once per mount. A document is keyed by its slug, so a new page is a new editor.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // A change from outside — a reload after a conflict — replaces the text without reporting it
  // back, or the page would save what it had just loaded.
  useEffect(() => {
    const model = editor.current?.getModel()
    if (model && model.getValue() !== value) model.setValue(value)
  }, [value])

  useEffect(() => {
    paintTheme(theme)
  }, [theme])

  return <div className="wb-doc-editor" ref={host} />
}
