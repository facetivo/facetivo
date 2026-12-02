import '@testing-library/jest-dom/vitest'
import { act, render, waitFor } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'

const mocks = vi.hoisted(() => {
  const models: Array<{ value: string; dispose: ReturnType<typeof vi.fn>; getValue: () => string; getFullModelRange: () => object }> = []
  const instances: Array<{ getValue: () => string; setValue: (value: string) => void; executeEdits: (_source: string, edits: Array<{ text: string }>) => void;
    onDidChangeModelContent: (callback: () => void) => { dispose: ReturnType<typeof vi.fn> }; getModel: () => typeof models[number];
    dispose: ReturnType<typeof vi.fn>; updateOptions: ReturnType<typeof vi.fn>; type: (value: string) => void }> = []
  const providers: Array<{ provideCompletionItems: (model: unknown, position: object) => { suggestions: unknown[] } }> = []
  return { models, instances, providers,
    defineTheme: vi.fn(), setTheme: vi.fn(),
    createModel: vi.fn((value: string) => {
      const model = { value, dispose: vi.fn(), getValue: () => model.value, getFullModelRange: () => ({}) }
      models.push(model)
      return model
    }),
    create: vi.fn((_host: unknown, options: { model: typeof models[number] }) => {
      let changed = () => {}
      const instance = {
        getValue: () => options.model.value,
        getModel: () => options.model,
        setValue: (value: string) => { options.model.value = value; changed() },
        executeEdits: (_source: string, edits: Array<{ text: string }>) => { options.model.value = edits[0].text; changed() },
        onDidChangeModelContent: (callback: () => void) => { changed = callback; return { dispose: vi.fn() } },
        dispose: vi.fn(), updateOptions: vi.fn(),
        type: (value: string) => { options.model.value = value; changed() },
      }
      instances.push(instance)
      return instance
    }),
    register: vi.fn((_language: string, provider: typeof providers[number]) => { providers.push(provider); return { dispose: vi.fn() } }),
  }
})
vi.mock('monaco-editor/editor/editor.api', () => ({
  editor: { create: mocks.create, createModel: mocks.createModel, defineTheme: mocks.defineTheme, setTheme: mocks.setTheme, setModelLanguage: vi.fn() },
  languages: { registerCompletionItemProvider: mocks.register, CompletionItemKind: { Struct: 1, Field: 2, Keyword: 3 } },
}))
vi.mock('monaco-editor/editor/editor.worker?worker', () => ({ default: class { kind = 'editor' } }))
vi.mock('monaco-editor/language/json/json.worker?worker', () => ({ default: class { kind = 'json' } }))
vi.mock('monaco-editor/languages/definitions/html/register', () => ({}))
vi.mock('monaco-editor/languages/definitions/markdown/register', () => ({}))
vi.mock('monaco-editor/languages/definitions/sql/register', () => ({}))
vi.mock('monaco-editor/language/json/monaco.contribution', () => ({}))
vi.mock('monaco-editor/editor/contrib/suggest/browser/suggestController', () => ({}))
vi.mock('monaco-editor/editor/contrib/snippet/browser/snippetController2', () => ({}))
import SourceEditor from '../documents/SourceEditor'
import SqlEditor from '../../pages/dashboards/explore/SqlEditor'
import { JsonEditor } from '../JsonEditor'

it('Source/SQL/JSON external sync does not report input, user edits do, and independent models are disposed', () => {
  const sourceChange = vi.fn(), sqlChange = vi.fn(), jsonChange = vi.fn()
  const content = (value: string) => <I18nProvider>
    <SourceEditor value={value} onChange={sourceChange} theme="light" label="Document" format="markdown" />
    <SqlEditor value={value} onChange={sqlChange} label="Query" placeholder="SQL" tables={[]} columns={[]} />
    <JsonEditor value={value} onChange={jsonChange} />
  </I18nProvider>
  const before = mocks.instances.length
  const view = render(content('Original'))
  const instances = mocks.instances.slice(before)
  view.rerender(content('External'))
  expect(mocks.instances.slice(before)).toEqual(instances)
  expect(instances.map((instance) => instance.getValue())).toEqual(['External', 'External', 'External'])
  expect(sourceChange).not.toHaveBeenCalled()
  expect(sqlChange).not.toHaveBeenCalled()
  expect(jsonChange).not.toHaveBeenCalled()
  act(() => instances.forEach((instance) => instance.type('Input')))
  expect(sourceChange).toHaveBeenLastCalledWith('Input')
  expect(sqlChange).toHaveBeenLastCalledWith('Input')
  expect(jsonChange).toHaveBeenLastCalledWith('Input')
  view.unmount()
  for (const instance of instances) {
    expect(instance.dispose).toHaveBeenCalledOnce()
    expect(instance.getModel().dispose).toHaveBeenCalledOnce()
  }
  expect(mocks.register.mock.results.at(-1)!.value.dispose).toHaveBeenCalledOnce()
})

it('editors do not override the shared theme and JSON requests always route to the JSON worker', async () => {
  document.documentElement.dataset.theme = 'dark'
  render(<I18nProvider><SourceEditor value="" onChange={() => {}} theme="dark" label="Document" format="html" />
    <SqlEditor value="" onChange={() => {}} label="Query" placeholder="" tables={[]} columns={[]} /><JsonEditor value="{}" onChange={() => {}} /></I18nProvider>)
  expect(mocks.defineTheme.mock.calls.every(([name]) => name === 'facetivo-workbench')).toBe(true)
  const environment = (self as unknown as { MonacoEnvironment: { getWorker: (_module: string, label: string) => { kind: string } } }).MonacoEnvironment
  expect(environment.getWorker('', 'json').kind).toBe('json')
  expect(environment.getWorker('', 'sql').kind).toBe('editor')
  document.documentElement.dataset.theme = 'light'
  await waitFor(() => expect(mocks.defineTheme.mock.calls.at(-1)![1].base).toBe('vs'))
})

it('SQL completion applies only to its own model without leaking dataset names from other editors', () => {
  render(<I18nProvider><SqlEditor value="" onChange={() => {}} label="Query" placeholder="" tables={['private_table']} columns={[]} /></I18nProvider>)
  const provider = mocks.providers.at(-1)!
  expect(mocks.register).toHaveBeenLastCalledWith('sql', expect.anything())
  expect(provider.provideCompletionItems({ getWordUntilPosition: () => ({ word: '', startColumn: 1, endColumn: 1 }) },
    { lineNumber: 1 }).suggestions).toEqual([])
})
