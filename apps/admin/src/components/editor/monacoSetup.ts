import { loader } from '@monaco-editor/react'
import { monaco } from '@console/lib/monacoCore'
import 'monaco-editor/languages/definitions/yaml/register'

// Keep the editor available on installations without access to a CDN.
loader.config({ monaco })

// The console has one theme; reading it here rather than taking it as a prop is what keeps this file
// from standing between two packages that already disagree about who owns it.
export const currentTheme = () =>
  document.documentElement.dataset.theme === 'dark' ? 'vs-dark' : 'light'

export { monaco }
