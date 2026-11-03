import { useEffect, useRef } from 'react'
import * as monaco from 'monaco-editor/editor/editor.api'
// The JSON language is a service, not a grammar: it brings the tokeniser, the folding rules and the
// squiggle that says a comma is out of place.
import 'monaco-editor/language/json/monaco.contribution'
import editorWorker from 'monaco-editor/editor/editor.worker?worker'

// The editor lays out and tokenises in a worker. Setting this twice (the SQL editor sets it too) is
// harmless: it is the same worker, and whichever module loads first wins by writing the same thing.
;(self as unknown as { MonacoEnvironment: monaco.Environment }).MonacoEnvironment = {
  getWorker: () => new editorWorker(),
}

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
  const listener = useRef(onChange)
  listener.current = onChange

  useEffect(() => {
    if (!host.current) return
    const instance = monaco.editor.create(host.current, {
      value,
      language: 'json',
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
      listener.current(instance.getValue())
    })
    return () => {
      subscription.dispose()
      instance.dispose()
      editor.current = null
    }
    // Created once: a new value is written through the effect below, not by rebuilding the editor.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // A value from outside (a file, a reset) replaces the text. `setValue` fires the change listener,
  // so the flag keeps that from being read as the reader typing.
  useEffect(() => {
    const instance = editor.current
    if (!instance) return
    if (instance.getValue() === value) return
    instance.setValue(value)
  }, [value])

  return <div className="wb-json-editor" ref={host} style={{ height }} />
}
