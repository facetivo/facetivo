import { loader } from '@monaco-editor/react'
import * as monaco from 'monaco-editor/editor/editor.api'
import 'monaco-editor/basic-languages/monaco.contribution'
import EditorWorker from 'monaco-editor/editor/editor.worker?worker'

// The editor is bundled rather than fetched: this console runs where the network is not a given, and
// a CDN request is the one thing on the page that would need it. Highlighting needs no language
// service, so the plain worker is the only one — for YAML and for SQL alike.
loader.config({ monaco })
self.MonacoEnvironment = { getWorker: () => new EditorWorker() }

// The console has one theme; reading it here rather than taking it as a prop is what keeps this file
// from standing between two packages that already disagree about who owns it.
export const currentTheme = () =>
  document.documentElement.dataset.theme === 'dark' ? 'vs-dark' : 'light'

export { monaco }
