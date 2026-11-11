import Editor from '@monaco-editor/react'
import { currentTheme } from '../editor/monacoSetup'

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
