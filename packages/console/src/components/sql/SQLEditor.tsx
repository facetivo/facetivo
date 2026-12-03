import { useEffect, useRef } from 'react'
import Editor, { type OnMount } from '@monaco-editor/react'
import type { editor, IPosition } from 'monaco-editor/editor/editor.api'
import 'monaco-editor/editor/contrib/suggest/browser/suggestController'
import '../../lib/monaco'
import { observeEditorTheme, syncEditorTheme, workbenchEditorTheme } from '../../lib/workbenchEditorTheme'

export interface SQLEditorHandle {
  selection: () => { from: number; to: number }
  insert: (text: string) => void
  reveal: (offset: number) => void
}

export interface SQLCompletion {
  label: string
  text: string
  detail?: string
}

export default function SQLEditor({ value, onChange, onRun, onReady, dark, workbenchTheme = false, label, completions }: {
  value: string
  onChange: (value: string) => void
  onRun: () => void
  onReady: (editor: SQLEditorHandle | null) => void
  dark: boolean
  workbenchTheme?: boolean
  label: string
  completions: SQLCompletion[]
}) {
  const run = useRef(onRun)
  const ready = useRef(onReady)
  const choices = useRef(completions)
  const subscription = useRef<{ dispose: () => void }>(null)
  run.current = onRun
  ready.current = onReady
  choices.current = completions
  useEffect(() => () => {
    subscription.current?.dispose()
    ready.current(null)
  }, [])

  const onMount: OnMount = (instance, monaco) => {
    const model = instance.getModel()
    if (!model) return
    instance.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyCode.Enter, () => run.current())
    subscription.current = monaco.languages.registerCompletionItemProvider('sql', {
      triggerCharacters: ['@'],
      provideCompletionItems: (candidate: editor.ITextModel, position: IPosition) => {
        if (candidate !== model) return { suggestions: [] }
        const word = candidate.getWordUntilPosition(position)
        const symbol = candidate.getLineContent(position.lineNumber)[word.startColumn - 2] === '@'
        const range = new monaco.Range(position.lineNumber, word.startColumn - Number(symbol), position.lineNumber, word.endColumn)
        return { suggestions: choices.current.filter((choice) => !symbol || choice.text.startsWith('@')).map((choice) => ({
          label: choice.label, detail: choice.detail, insertText: choice.text,
          kind: monaco.languages.CompletionItemKind.Field, range,
        })) }
      },
    })
    ready.current({
      selection: () => {
        const selection = instance.getSelection()
        if (!selection) return { from: 0, to: 0 }
        return { from: model.getOffsetAt(selection.getStartPosition()), to: model.getOffsetAt(selection.getEndPosition()) }
      },
      insert: (text) => {
        const range = instance.getSelection()
        if (range) {
          instance.pushUndoStop()
          instance.executeEdits('sql-catalog', [{ range, text, forceMoveMarkers: true }])
          instance.pushUndoStop()
          instance.focus()
        }
      },
      reveal: (offset) => {
        const position = model.getPositionAt(offset)
        instance.setPosition(position)
        instance.revealPositionInCenter(position)
        instance.focus()
      },
    })
  }

  useEffect(() => workbenchTheme ? observeEditorTheme() : undefined, [workbenchTheme])

  const options: editor.IStandaloneEditorConstructionOptions = {
    ariaLabel: label, minimap: { enabled: false }, scrollBeyondLastLine: false,
    fontSize: 13, tabSize: 2, automaticLayout: true, padding: { top: 10, bottom: 10 }, wordWrap: 'on',
    wordBasedSuggestions: 'off', quickSuggestions: { other: true, comments: false, strings: false },
  }
  return <Editor language="sql" height="100%" theme={workbenchTheme ? workbenchEditorTheme : dark ? 'vs-dark' : 'light'}
    beforeMount={workbenchTheme ? () => { syncEditorTheme() } : undefined} value={value}
    onChange={(next) => onChange(next ?? '')} onMount={onMount} options={options} />
}
