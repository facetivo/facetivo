import { useEffect, useRef } from 'react'
import * as monaco from 'monaco-editor/editor/editor.api'
// One grammar, registered by name: a statement is SQL and nothing else, and the package's
// "all languages" entry would pull every grammar in the world for a field of one line's work.
import 'monaco-editor/languages/definitions/sql/register'
import editorWorker from 'monaco-editor/editor/editor.worker?worker'
// The core API is an editor without opinions: the list of suggestions, and the widget it is drawn
// in, are contributions. A build that wants them names them.
import 'monaco-editor/editor/contrib/suggest/browser/suggestController'
import 'monaco-editor/editor/contrib/snippet/browser/snippetController2'

// The editor lays out and tokenises in a worker, and this is where it is told which one. Setting it
// twice (the document editor sets it too) is harmless: it is the same worker.
;(self as unknown as { MonacoEnvironment: monaco.Environment }).MonacoEnvironment = {
  getWorker: () => new editorWorker(),
}

// The editor's own backgrounds are not this app's: `vs-dark` is #1e1e1e against a page that is nearly
// black, so the pane reads as a lighter strip inside it. Painted from the same custom properties
// everything else uses — and a custom property is three numbers, which the colour registry refuses.
function paintTheme(choice: 'light' | 'dark') {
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
  // The suggestion list is painted from these colours, not from CSS: a theme that names only its
  // background leaves the list drawing text in a colour nothing else on the page uses.
  const ink = choice === 'dark' ? '#e5e5e7' : '#18181b'
  const paper = choice === 'dark' ? '#27272a' : '#ffffff'
  monaco.editor.defineTheme(`facetivo-${choice}`, {
    base: choice === 'dark' ? 'vs-dark' : 'vs',
    inherit: true,
    rules: [],
    colors: {
      'editor.background': background,
      'editorGutter.background': background,
      'editorSuggestWidget.background': paper,
      'editorSuggestWidget.foreground': ink,
      'editorSuggestWidget.border': choice === 'dark' ? '#3f3f46' : '#e4e4e7',
      'editorSuggestWidget.selectedBackground': choice === 'dark' ? '#3f3f46' : '#e8eaf0',
      'editorSuggestWidget.selectedForeground': ink,
      'editorSuggestWidget.highlightForeground': choice === 'dark' ? '#93c5fd' : '#1d4ed8',
      'editorWidget.background': paper,
      'editorWidget.foreground': ink,
      'editorWidget.border': choice === 'dark' ? '#3f3f46' : '#e4e4e7',
    },
  })
  monaco.editor.setTheme(`facetivo-${choice}`)
}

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
function currentTheme(): 'light' | 'dark' {
  const marked = document.documentElement.dataset.theme
  if (marked === 'dark' || marked === 'light') return marked
  return document.documentElement.classList.contains('dark') ? 'dark' : 'light'
}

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
  const host = useRef<HTMLDivElement | null>(null)
  const editor = useRef<monaco.editor.IStandaloneCodeEditor | null>(null)
  // The editor is created once, so the callbacks it calls have to be the current ones rather than the
  // ones that existed at creation time.
  const report = useRef(onChange)
  report.current = onChange
  const names = useRef({ tables, columns })
  names.current = { tables, columns }

  useEffect(() => {
    const element = host.current
    if (!element) return
    const theme = currentTheme()
    paintTheme(theme)
    const created = monaco.editor.create(element, {
      value,
      language: 'sql',
      theme: `facetivo-${theme}`,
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

    const subscription = created.onDidChangeModelContent(() => report.current(created.getValue()))

    // One provider for this editor: the datasets, the columns last seen, and the words. Registered
    // per mount because the names change with the panel, and disposed with it.
    const provider = monaco.languages.registerCompletionItemProvider('*', {
      triggerCharacters: ['"', ' ', '.'],
      provideCompletionItems(model, position) {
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
            detail: 'dataset',
            range,
          })
        }
        for (const column of names.current.columns.filter(wants)) {
          suggestions.push({
            label: column,
            kind: kind.Field,
            insertText: `"${column}"`,
            detail: 'column',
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
      editor.current = null
    }
    // Created once per mount; the names it suggests are read through a ref.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // A statement replaced from outside — a reload, or a discarded draft — replaces the text without
  // reporting it back, or the page would save what it had just loaded.
  useEffect(() => {
    const instance = editor.current
    if (!instance) return
    if (instance.getValue() === value) return
    instance.setValue(value)
  }, [value])

  // The page's own choice of light or dark can change while this is open.
  useEffect(() => {
    const observer = new MutationObserver(() => paintTheme(currentTheme()))
    observer.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme', 'class'] })
    return () => observer.disconnect()
  }, [])

  return <div className="wb-sql-editor" ref={host} />
}
