import 'monaco-editor/languages/definitions/sql/register'
import { loader } from '@monaco-editor/react'
import { monaco } from './monacoCore'

// @monaco-editor/react fetches the editor from a CDN unless it is handed one. The console runs on
// an internal network, so the editor ships with it.
loader.config({ monaco })

// Nothing to export: importing this module is what hands monaco to the loader, and the dialog
// imports it lazily so the editor is not part of the console's first load.
export {}
