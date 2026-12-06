import { useEffect, useRef } from 'react'
import { monaco } from '../../lib/monacoCore'
import { observeEditorTheme, syncEditorTheme } from '../../lib/workbenchEditorTheme'
import 'monaco-editor/languages/definitions/sql/register'
import 'monaco-editor/languages/definitions/markdown/register'
import 'monaco-editor/languages/definitions/yaml/register'
import 'monaco-editor/language/json/monaco.contribution'
import './promql'

export type CodeEditorProps = {
  id: string
  label: string
  language: 'sql' | 'json' | 'yaml' | 'markdown' | 'plaintext' | 'promql'
  value: string
  onChange: (value: string) => void
  descriptionId?: string
  invalid?: boolean
  required?: boolean
  readOnly?: boolean
  autoFocus?: boolean
  placeholder?: string
}

export default function CodeEditor(props: CodeEditorProps) {
  const { id, label, language, value, descriptionId, invalid, readOnly, placeholder, required } = props
  const host = useRef<HTMLDivElement>(null)
  const editor = useRef<monaco.editor.IStandaloneCodeEditor | null>(null)
  const latest = useRef(props)
  latest.current = props
  const syncing = useRef(false)

  useEffect(() => {
    if (!host.current) return
    const { value, label, readOnly, autoFocus, placeholder } = latest.current
    const stopTheme = observeEditorTheme()
    const model = monaco.editor.createModel(value, language)
    const instance = monaco.editor.create(host.current, {
      model,
      theme: syncEditorTheme(),
      ariaLabel: label,
      readOnly,
      placeholder,
      automaticLayout: true,
      minimap: { enabled: false },
      lineNumbersMinChars: 2,
      folding: language === 'json',
      autoClosingBrackets: 'never',
      autoClosingQuotes: 'never',
      autoSurround: 'never',
      quickSuggestions: language === 'json',
      wordBasedSuggestions: 'off',
      wordWrap: 'on',
      scrollBeyondLastLine: false,
      fontSize: 13,
      lineHeight: 21,
      padding: { top: 6, bottom: 6 },
      tabSize: 2,
      tabFocusMode: true,
      editContext: false,
      renderLineHighlight: 'none',
      scrollbar: { alwaysConsumeMouseWheel: false },
    })
    editor.current = instance
    const subscription = instance.onDidChangeModelContent(() => {
      if (!syncing.current) latest.current.onChange(instance.getValue())
    })
    const focus = autoFocus ? requestAnimationFrame(() => instance.focus()) : undefined
    return () => {
      if (focus !== undefined) cancelAnimationFrame(focus)
      subscription.dispose()
      instance.dispose()
      model.dispose()
      stopTheme()
      editor.current = null
    }
  }, [language])

  useEffect(() => {
    const instance = editor.current
    if (!instance || instance.getValue() === value) return
    syncing.current = true
    try {
      instance.setValue(value)
    } finally {
      syncing.current = false
    }
  }, [language, value])

  useEffect(() => {
    const instance = editor.current
    if (!instance) return
    instance.updateOptions({ ariaLabel: label, readOnly: Boolean(readOnly), placeholder })
    const input = host.current?.querySelector('[role="textbox"]')
    if (!input) return
    input.id = id
    if (descriptionId) input.setAttribute('aria-describedby', descriptionId)
    else input.removeAttribute('aria-describedby')
    if (invalid) input.setAttribute('aria-invalid', 'true')
    else input.removeAttribute('aria-invalid')
    if (required) input.setAttribute('aria-required', 'true')
    else input.removeAttribute('aria-required')
  }, [language, id, label, descriptionId, invalid, readOnly, placeholder, required])

  return <div className="code-field-editor" ref={host} />
}
