import * as monaco from 'monaco-editor/editor/editor.api'
import 'monaco-editor/languages/definitions/sql/register'
import EditorWorker from 'monaco-editor/editor/editor.worker?worker'
import { loader } from '@monaco-editor/react'

// @monaco-editor/react fetches the editor from a CDN unless it is handed one. The console runs on
// an internal network, so the editor ships with it: the core, SQL highlighting (monarch, so no
// language service of its own) and the single worker the core asks for.
const environment = self as typeof self & { MonacoEnvironment?: monaco.Environment }
environment.MonacoEnvironment ??= {
  getWorker: () => new EditorWorker(),
}

loader.config({ monaco })

// Nothing to export: importing this module is what hands monaco to the loader, and the dialog
// imports it lazily so the editor is not part of the console's first load.
export {}
