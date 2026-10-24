import Editor, { loader } from '@monaco-editor/react'
import * as monaco from 'monaco-editor/editor/editor.api'
import 'monaco-editor/basic-languages/monaco.contribution'
import EditorWorker from 'monaco-editor/editor/editor.worker?worker'

// The editor is bundled rather than fetched: this console runs where the network is not a given, and
// a CDN request is the one thing on the page that would need it.
loader.config({ monaco })

// Highlighting YAML needs no language service, so the plain worker is the only one.
self.MonacoEnvironment = { getWorker: () => new EditorWorker() }

// The console has one theme; reading it here rather than taking it as a prop is what keeps this file
// from standing between two packages that already disagree about who owns it.
const currentTheme = () =>
  document.documentElement.dataset.theme === 'dark' ? 'vs-dark' : 'light'

export default function MonacoYaml({
  value,
  onChange,
}: {
  value: string
  onChange: (next: string) => void
}) {
  // As tall as what is written, within reason: a three-line fragment in a box the height of a page is
  // a box that says "there should be more here" when there is not.
  const height = Math.min(320, Math.max(120, (value.split('\n').length + 1) * 20))

  return (
    <div className="yaml-editor">
      <Editor
        height={`${height}px`}
        language="yaml"
        value={value}
        theme={currentTheme()}
        onChange={(next) => onChange(next ?? '')}
        options={{
          minimap: { enabled: false },
          lineNumbers: 'off',
          glyphMargin: false,
          folding: false,
          scrollBeyondLastLine: false,
          renderLineHighlight: 'none',
          overviewRulerLanes: 0,
          fontSize: 12,
          tabSize: 2,
          wordWrap: 'on',
          padding: { top: 8, bottom: 8 },
        }}
      />
    </div>
  )
}
