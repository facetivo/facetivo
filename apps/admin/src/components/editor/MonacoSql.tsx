import { useRef } from 'react'
import Editor from '@monaco-editor/react'
import { currentTheme, monaco } from './monacoSetup'

/**
 * The statement box, for a console that also has somewhere to run it.
 *
 * Monaco is a few megabytes, so this module is loaded when a workbench is first opened — the drawer
 * appears with a plain textarea until then, and the two take the same input. What it buys is the
 * thing a debugging box is for: the statement is coloured, and it is the thing the keyboard is in.
 *
 * `onRun` is bound to ⌘↵ inside the editor rather than as a page handler, because a page handler
 * fires wherever the focus is — including in the box where somebody is typing a search.
 */
export default function MonacoSql({
  value,
  onChange,
  onRun,
}: {
  value: string
  onChange: (next: string) => void
  onRun: () => void
}) {
  const run = useRef(onRun)
  run.current = onRun

  return (
    <Editor
      height="100%"
      language="sql"
      value={value}
      theme={currentTheme()}
      onChange={(next) => onChange(next ?? '')}
      onMount={(editor) => {
        editor.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyCode.Enter, () => run.current())
      }}
      options={{
        minimap: { enabled: false },
        glyphMargin: false,
        folding: false,
        lineNumbersMinChars: 3,
        scrollBeyondLastLine: false,
        renderLineHighlight: 'none',
        overviewRulerLanes: 0,
        fontSize: 12.5,
        tabSize: 2,
        wordWrap: 'on',
        automaticLayout: true,
        padding: { top: 8, bottom: 8 },
        scrollbar: { verticalScrollbarSize: 8, horizontalScrollbarSize: 8 },
      }}
    />
  )
}
