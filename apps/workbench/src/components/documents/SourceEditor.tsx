import { useEffect, useImperativeHandle, useRef, type Ref } from 'react'
import type { DocumentFormat } from '@console/types'
import { monaco } from '@console/lib/monacoCore'
import { observeEditorTheme, syncEditorTheme } from '@console/lib/workbenchEditorTheme'
// Two languages, registered by name: a page is markdown or html, and the package's "all languages"
// entry pulls every grammar in the world. Whatever a page is not costs nothing at run time, and
// both grammars together are smaller than the editor around them.
import 'monaco-editor/languages/definitions/html/register'
import 'monaco-editor/languages/definitions/markdown/register'

// The editor, not the page: what it is given is text and what it reports is text, so the document
// component does not know which editor is drawing it — or, since a page has a format, in which
// language it is being tokenised.
export default function SourceEditor({
  insertRef,
  value,
  onChange,
  theme,
  label,
  format,
}: {
  insertRef?: Ref<(block: string) => boolean>
  value: string
  onChange: (next: string) => void
  theme: 'light' | 'dark'
  label: string
  format: DocumentFormat
}) {
  const host = useRef<HTMLDivElement>(null)
  const editor = useRef<monaco.editor.IStandaloneCodeEditor | null>(null)
  useImperativeHandle(insertRef, () => (block) => {
    const instance = editor.current
    const position = instance?.getPosition()
    const model = instance?.getModel()
    if (!instance || !position || !model) return false
    // Insert at the caret even with a selection. Keep existing prose and undo the block as one edit.
    let offset = model.getOffsetAt(position)
    const current = model.getValue()
    // A full HTML document opens with the caret before the doctype. Keep inserted markup in its body.
    if (model.getLanguageId() === 'html') {
      const body = /<body\b[^>]*>/i.exec(current)
      if (body) {
        const start = body.index + body[0].length
        const end = current.toLowerCase().lastIndexOf('</body>')
        offset = Math.min(Math.max(offset, start), end < start ? current.length : end)
      }
    }
    const text = (offset ? '\n\n' : '') + block + (offset < current.length ? '\n\n' : '\n')
    instance.pushUndoStop()
    const range = monaco.Range.fromPositions(model.getPositionAt(offset))
    const ok = instance.executeEdits('insert-data', [{ range, text, forceMoveMarkers: true }], () => {
      const end = model.getPositionAt(offset + text.length)
      return [monaco.Selection.fromPositions(end)]
    })
    instance.pushUndoStop()
    if (ok) requestAnimationFrame(() => {
      if (editor.current !== instance) return
      instance.focus()
      instance.revealPositionInCenterIfOutsideViewport(instance.getPosition() ?? position)
    })
    return ok
  }, [])
  // The editor is created once, so the callback it calls has to be the current one rather than the
  // one that existed at creation time.
  const report = useRef(onChange)
  report.current = onChange
  // A change this component made itself, on its way in or out of the editor. `setValue` fires the
  // same event a keystroke does, and a page that reported it back would call a discarded draft an
  // edit and write it again a second later.
  const ours = useRef(false)
  const initial = useRef({ value, format, theme, label })

  useEffect(() => {
    const { value, format, theme, label } = initial.current
    const element = host.current
    if (!element) return
    const stopTheme = observeEditorTheme(theme)
    const model = monaco.editor.createModel(value, format)
    const created = monaco.editor.create(element, {
      model,
      theme: syncEditorTheme(theme),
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
      model.dispose()
      stopTheme()
      editor.current = null
    }
    // Created once per mount. A document is keyed by its ID, so a new page is a new editor.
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
    try { instance.executeEdits('external', [{ range: model.getFullModelRange(), text: value }]) }
    finally { ours.current = false }
  }, [value])

  // Declaring a page the other format re-tokenises the same text: nothing is converted, so nothing
  // can be lost by trying it.
  useEffect(() => {
    const model = editor.current?.getModel()
    if (model) monaco.editor.setModelLanguage(model, format)
  }, [format])

  useEffect(() => { syncEditorTheme(theme) }, [theme])
  useEffect(() => { editor.current?.updateOptions({ ariaLabel: label }) }, [label])

  return <div className="wb-doc-editor" ref={host} />
}
