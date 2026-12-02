import { useEffect, useRef } from 'react'
import { monaco, observeEditorTheme, syncEditorTheme } from '../../../components/editor/editor'
import { useI18n } from '@console/i18n'
// One grammar, registered by name: a statement is SQL and nothing else, and the package's
// "all languages" entry would pull every grammar in the world for a field of one line's work.
import 'monaco-editor/languages/definitions/sql/register'
import 'monaco-editor/editor/contrib/suggest/browser/suggestController'
import 'monaco-editor/editor/contrib/snippet/browser/snippetController2'

// What a statement is made of. The words are the ones a dialect will accept, grouped so the list
// reads as clauses, functions and nothing else.
const KEYWORDS = [
  'select', 'from', 'where', 'group by', 'having', 'order by', 'limit', 'join', 'left join',
  'on', 'and', 'or', 'not', 'as', 'distinct', 'case', 'when', 'then', 'else', 'end',
  'sum', 'count', 'avg', 'min', 'max', 'round', 'coalesce', 'date_trunc',
]

/**
 * The editor a statement is written in. What it is given is text and what it reports is text, so the
 * page does not know it is monaco — but a statement is a thing with names in it, so it is offered
 * the names it could mean: the datasets a reader may ask, the columns they last looked at, and the
 * words every statement starts with.
 */
export default function SqlEditor({
  value,
  onChange,
  label,
  placeholder,
  tables,
  columns,
}: {
  value: string
  onChange: (next: string) => void
  label: string
  placeholder: string
  tables: string[]
  columns: string[]
}) {
  const { t } = useI18n()
  const translate = useRef(t)
  translate.current = t
  const ours = useRef(false)
  const host = useRef<HTMLDivElement | null>(null)
  const editor = useRef<monaco.editor.IStandaloneCodeEditor | null>(null)
  // The editor is created once, so the callbacks it calls have to be the current ones rather than the
  // ones that existed at creation time.
  const report = useRef(onChange)
  report.current = onChange
  const names = useRef({ tables, columns })
  names.current = { tables, columns }
  const initial = useRef({ value, label, placeholder })

  useEffect(() => {
    const { value, label, placeholder } = initial.current
    const element = host.current
    if (!element) return
    const stopTheme = observeEditorTheme()
    const ownModel = monaco.editor.createModel(value, 'sql')
    const created = monaco.editor.create(element, {
      model: ownModel,
      theme: syncEditorTheme(),
      ariaLabel: label,
      placeholder,
      automaticLayout: true,
      minimap: { enabled: false },
      // A statement is read by an engine, not by a parser that forgives: brackets close themselves
      // because every one of them is a pair, but quotes do not, because an identifier is quoted by
      // hand and a stray one is a name nobody declared.
      autoClosingBrackets: 'always',
      autoClosingQuotes: 'never',
      autoSurround: 'never',
      // Only the names this page can vouch for: a word taken from elsewhere in the text would be a
      // suggestion nobody checked.
      wordBasedSuggestions: 'off',
      suggestOnTriggerCharacters: true,
      quickSuggestions: { other: true, comments: false, strings: false },
      tabSize: 2,
      folding: false,
      lineNumbers: 'off',
      glyphMargin: false,
      lineDecorationsWidth: 8,
      wordWrap: 'on',
      scrollBeyondLastLine: false,
      renderLineHighlight: 'none',
      overviewRulerLanes: 0,
      fontSize: 13,
      lineHeight: 20,
      padding: { top: 10, bottom: 10 },
    })
    editor.current = created

    const subscription = created.onDidChangeModelContent(() => { if (!ours.current) report.current(created.getValue()) })

    // One provider for this editor: the datasets, the columns last seen, and the words. Registered
    // per mount because the names change with the panel, and disposed with it.
    const provider = monaco.languages.registerCompletionItemProvider('sql', {
      triggerCharacters: ['"', ' ', '.'],
      provideCompletionItems(model, position) {
        if (model !== ownModel) return { suggestions: [] }
        const word = model.getWordUntilPosition(position)
        const range = {
          startLineNumber: position.lineNumber,
          endLineNumber: position.lineNumber,
          startColumn: word.startColumn,
          endColumn: word.endColumn,
        }
        const kind = monaco.languages.CompletionItemKind
        const wants = (text: string) => text.toLowerCase().startsWith(word.word.toLowerCase())
        const suggestions: monaco.languages.CompletionItem[] = []

        for (const slug of names.current.tables.filter(wants)) {
          suggestions.push({
            label: `"${slug}"`,
            kind: kind.Struct,
            insertText: `"${slug}"`,
            detail: translate.current('nav.datasets'),
            range,
          })
        }
        for (const column of names.current.columns.filter(wants)) {
          suggestions.push({
            label: column,
            kind: kind.Field,
            insertText: `"${column}"`,
            detail: translate.current('datasets.columnName'),
            range,
          })
        }
        for (const phrase of KEYWORDS.filter(wants)) {
          suggestions.push({
            label: phrase.toUpperCase(),
            kind: kind.Keyword,
            insertText: phrase.toUpperCase(),
            range,
          })
        }
        return { suggestions }
      },
    })

    return () => {
      provider.dispose()
      subscription.dispose()
      created.dispose()
      ownModel.dispose()
      stopTheme()
      editor.current = null
    }
    // Created once per mount; the names it suggests are read through a ref.
  }, [])

  // A statement replaced from outside — a reload, or a discarded draft — replaces the text without
  // reporting it back, or the page would save what it had just loaded.
  useEffect(() => {
    const instance = editor.current
    if (!instance) return
    if (instance.getValue() === value) return
    ours.current = true
    try { instance.setValue(value) } finally { ours.current = false }
  }, [value])

  useEffect(() => { editor.current?.updateOptions({ ariaLabel: label, placeholder }) }, [label, placeholder])

  return <div className="wb-sql-editor" ref={host} />
}
