import { useEffect, useRef } from 'react'
import { monaco, observeEditorTheme, syncEditorTheme } from './editor/editor'
// The JSON language is a service, not a grammar: it brings the tokeniser, the folding rules and the
// squiggle that says a comma is out of place.
import 'monaco-editor/language/json/monaco.contribution'

/**
 * A JSON document with a line number, folding, and a complaint when it does not parse.
 *
 * It exists for the dashboard body: a layout is easier to change by editing four numbers than by
 * dragging, and a plain textarea gives no answer to "is this still valid" until something else
 * reads it.
 */
export function JsonEditor({
  value,
  onChange,
  height = 'min(30rem, 58vh)',
}: {
  value: string
  onChange: (next: string) => void
  height?: string
}) {
  const host = useRef<HTMLDivElement>(null)
  const editor = useRef<monaco.editor.IStandaloneCodeEditor | null>(null)
  // The callback changes identity every render; the editor is created once, so it reads the current
  // one through a ref rather than keeping the first.
  const ours = useRef(false)
  const initialValue = useRef(value)
  const listener = useRef(onChange)
  listener.current = onChange

  useEffect(() => {
    if (!host.current) return
    const stopTheme = observeEditorTheme()
    const model = monaco.editor.createModel(initialValue.current, 'json')
    const instance = monaco.editor.create(host.current, {
      model,
      theme: syncEditorTheme(),
      automaticLayout: true,
      minimap: { enabled: false },
      lineNumbers: 'on',
      folding: true,
      scrollBeyondLastLine: false,
      fontSize: 12,
      fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace',
      tabSize: 2,
      renderLineHighlight: 'none',
      scrollbar: { alwaysConsumeMouseWheel: false },
    })
    editor.current = instance
    const subscription = instance.onDidChangeModelContent(() => {
      if (!ours.current) listener.current(instance.getValue())
    })
    return () => {
      subscription.dispose()
      instance.dispose()
      model.dispose()
      stopTheme()
      editor.current = null
    }
    // Created once: a new value is written through the effect below, not by rebuilding the editor.
  }, [])

  // A value from outside (a file, a reset) replaces the text. `setValue` fires the change listener,
  // so the flag keeps that from being read as the reader typing.
  useEffect(() => {
    const instance = editor.current
    if (!instance) return
    if (instance.getValue() === value) return
    ours.current = true
    try { instance.setValue(value) } finally { ours.current = false }
  }, [value])

  return <div className="wb-json-editor" ref={host} style={{ height }} />
}
