import * as monaco from 'monaco-editor/editor/editor.api'

export const workbenchEditorTheme = 'facetivo-workbench'

let painted = ''
let observer: MutationObserver | null = null
let readers = 0

export function syncEditorTheme(fallback: 'light' | 'dark' = 'light') {
  const root = document.documentElement
  const marked = root.dataset.theme
  const dark = marked === 'dark' || marked !== 'light' && (root.classList.contains('dark') || fallback === 'dark')
  const style = getComputedStyle(root)
  const color = (token: string, sharedToken: string, defaultValue: string) => {
    const parts = style.getPropertyValue(token).trim().split(/\s+/).map(Number)
    if (parts.length === 3 && parts.every(n => Number.isInteger(n) && n >= 0 && n <= 255)) {
      return '#' + parts.map(n => n.toString(16).padStart(2, '0')).join('')
    }
    const shared = style.getPropertyValue(sharedToken).trim()
    return /^#[\da-f]{6}$/i.test(shared) ? shared : defaultValue
  }
  const paper = color('--surface-primary', '--cui-color-background-default', dark ? '#1e2531' : '#ffffff')
  const ink = color('--text-primary', '--cui-color-text-default', dark ? '#edf1f7' : '#1b2637')
  const muted = color('--text-tertiary', '--cui-color-text-muted', dark ? '#abb8c9' : '#545e6e')
  const border = color('--border-light', '--cui-color-stroke-default', dark ? '#3a4456' : '#dee3eb')
  const selected = color('--surface-nav-selected', '--cui-color-background-active', dark ? '#2b3b5b' : '#e4ecff')
  const link = color('--link', '--cui-color-text-link', dark ? '#a4bfff' : '#2b53b3')
  const colors = {
    'editor.background': paper, 'editor.foreground': ink, 'editorGutter.background': paper,
    'editorLineNumber.foreground': muted, 'editorLineNumber.activeForeground': link,
    'editor.lineHighlightBorder': border, 'editor.lineHighlightBackground': paper,
    'editorSuggestWidget.background': paper, 'editorSuggestWidget.foreground': ink,
    'editorSuggestWidget.border': border, 'editorSuggestWidget.selectedBackground': selected,
    'editorSuggestWidget.selectedForeground': ink, 'editorSuggestWidget.highlightForeground': link,
    'editorSuggestWidget.focusHighlightForeground': link,
    'editorWidget.background': paper, 'editorWidget.foreground': ink, 'editorWidget.border': border,
  }
  const base = dark ? 'vs-dark' : 'vs'
  const signature = base + Object.values(colors).join('')
  if (painted !== signature) {
    monaco.editor.defineTheme(workbenchEditorTheme, { base, inherit: true, rules: [], colors })
    monaco.editor.setTheme(workbenchEditorTheme)
    painted = signature
  }
  return workbenchEditorTheme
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
