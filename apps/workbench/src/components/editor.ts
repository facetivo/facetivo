import * as monaco from 'monaco-editor/editor/editor.api'
import EditorWorker from 'monaco-editor/editor/editor.worker?worker'
import JsonWorker from 'monaco-editor/language/json/json.worker?worker'

// All editors share one worker route so module load order cannot change the JSON language service.
;(self as unknown as { MonacoEnvironment: monaco.Environment }).MonacoEnvironment = {
  getWorker: (_moduleId, label) => label === 'json' ? new JsonWorker() : new EditorWorker(),
}
export { monaco }

let painted = ''
let observer: MutationObserver | null = null
let readers = 0

export function syncEditorTheme(fallback: 'light' | 'dark' = 'light') {
  const root = document.documentElement
  const marked = root.dataset.theme
  const choice = marked === 'dark' || marked === 'light' ? marked : root.classList.contains('dark') ? 'dark' : fallback
  const parts = getComputedStyle(root).getPropertyValue('--surface-primary-alt').trim().split(/\s+/).map(Number)
  const background = parts.length === 3 && parts.every((n) => Number.isInteger(n) && n >= 0 && n <= 255)
    ? '#' + parts.map((n) => n.toString(16).padStart(2, '0')).join('') : choice === 'dark' ? '#18181b' : '#fafafa'
  const signature = `${choice}:${background}`
  if (painted !== signature) {
    const ink = choice === 'dark' ? '#e5e5e7' : '#18181b'
    const paper = choice === 'dark' ? '#27272a' : '#ffffff'
    const border = choice === 'dark' ? '#3f3f46' : '#e4e4e7'
    monaco.editor.defineTheme('facetivo-workbench', {
      base: choice === 'dark' ? 'vs-dark' : 'vs', inherit: true, rules: [],
      colors: {
        'editor.background': background, 'editorGutter.background': background,
        'editorSuggestWidget.background': paper, 'editorSuggestWidget.foreground': ink,
        'editorSuggestWidget.border': border,
        'editorSuggestWidget.selectedBackground': choice === 'dark' ? '#3f3f46' : '#e8eaf0',
        'editorSuggestWidget.selectedForeground': ink,
        'editorSuggestWidget.highlightForeground': choice === 'dark' ? '#93c5fd' : '#1d4ed8',
        'editorWidget.background': paper, 'editorWidget.foreground': ink, 'editorWidget.border': border,
      },
    })
    monaco.editor.setTheme('facetivo-workbench')
    painted = signature
  }
  return 'facetivo-workbench'
}

export function observeEditorTheme(fallback?: 'light' | 'dark') {
  syncEditorTheme(fallback)
  readers++
  if (!observer) {
    observer = new MutationObserver(() => syncEditorTheme())
    observer.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme', 'class', 'style'] })
  }
  return () => {
    if (--readers === 0) { observer?.disconnect(); observer = null }
  }
}
