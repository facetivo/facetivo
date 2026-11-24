import { useEffect, useState } from 'react'
import Editor from '@monaco-editor/react'
import type { Dataset, DatasetColumn, DatasetKind, DatasetMeasure } from '@console/types'
import { useI18n } from '@console/i18n'
import type { MessageKey } from '@console/i18n'
import { Button } from '@console/components/ui'

// A dataset travels as a file: what it means, and nothing about where this deployment reads it.
//
// The import happens inside one dataset's own dialog, so "what does importing do" always has one
// answer — it fills the row in front of you. The file's slug is ignored, its connection does not
// exist here, and its policy (enabled, restricted, grants) is not in the file at all. What is left
// is meaning: columns, measures, the description, and — for a virtual dataset — the query, which is
// the definition rather than a binding.

const FILE_KIND = 'facetivo.dataset/1'

export interface DatasetFile {
  kind: string
  exportedAt: string
  dataset: {
    slug: string
    name: string
    description: string
    kind: DatasetKind
    /** A virtual dataset is a query: the SQL travels with it, because it is the definition. */
    statement: string
    /** A table dataset keeps its own rows, so they are part of what it is, not a binding to a source. */
    rows?: unknown[][]
    defaultLocale: string
    columns: DatasetColumn[]
    measures: DatasetMeasure[]
  }
}

export function datasetFileOf(full: Dataset): DatasetFile {
  return {
    kind: FILE_KIND,
    exportedAt: new Date().toISOString(),
    dataset: {
      slug: full.slug,
      name: full.name,
      description: full.description,
      kind: full.kind,
      statement: full.statement,
      ...(full.kind === 'table' ? { rows: full.rows } : {}),
      defaultLocale: full.defaultLocale,
      columns: full.columns,
      measures: full.measures,
    },
  }
}

export function download(file: DatasetFile): void {
  const blob = new Blob([JSON.stringify(file, null, 2)], { type: 'application/json' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = `${file.dataset.slug || 'dataset'}.json`
  link.click()
  URL.revokeObjectURL(url)
}

class DatasetImportError extends Error {
  constructor(readonly key: MessageKey) {
    super(key)
  }
}

export function parse(text: string): DatasetFile {
  const raw = JSON.parse(text) as Partial<DatasetFile>
  if (raw.kind !== FILE_KIND || !raw.dataset) {
    throw new Error('not a dataset file')
  }
  if (!raw.dataset.name || !Array.isArray(raw.dataset.columns)) {
    throw new Error('a dataset file needs a name and columns')
  }
  if (raw.dataset.columns.length > 4096) throw new DatasetImportError('datasets.importSchemaNodes')
  let nodes = 0
  const columnOf = (value: unknown, depth = 1, anonymous = false): DatasetColumn => {
    if (depth > 64) throw new DatasetImportError('datasets.importSchemaDepth')
    if (++nodes > 4096) throw new DatasetImportError('datasets.importSchemaNodes')
    if (!value || typeof value !== 'object' || Array.isArray(value)) throw new Error('invalid schema node')
    const node = value as DatasetColumn
    if (typeof node.dataType !== 'string' || (!anonymous && (typeof node.name !== 'string' || !node.name))) {
      throw new Error('a schema field needs its source name and type')
    }
    if (node.name !== undefined && typeof node.name !== 'string') throw new Error('invalid schema name')
    if (anonymous && node.name) throw new DatasetImportError('datasets.importSchemaAnonymous')
    if (depth > 1 && node.expression) throw new DatasetImportError('datasets.importSchemaExpression')
    if (node.fields !== undefined && !Array.isArray(node.fields)) throw new Error('schema fields must be an array')
    if (node.fields && node.fields.length > 4096 - nodes) throw new DatasetImportError('datasets.importSchemaNodes')
    const column: DatasetColumn = {
      ...node,
      name: node.name ?? '',
      nativeType: node.nativeType ?? '',
      expression: node.expression ?? '',
      temporal: node.temporal ?? false,
      filterable: node.filterable ?? false,
      dimension: node.dimension ?? false,
      aggregatable: node.aggregatable ?? false,
      format: node.format ?? {},
      description: node.description ?? {},
      position: node.position ?? 0,
      ...(node.fields !== undefined ? { fields: node.fields.map((field) => columnOf(field, depth + 1)) } : {}),
    }
    for (const role of ['element', 'key', 'value'] as const) {
      if (node[role] !== undefined) column[role] = columnOf(node[role], depth + 1, true)
    }
    return column
  }
  return {
    ...raw,
    dataset: {
      ...raw.dataset,
      columns: raw.dataset.columns.map((column) => columnOf(column)),
      measures: raw.dataset.measures ?? [],
      ...(raw.dataset.rows === undefined ? {} : { rows: rowsOf(raw.dataset.rows, raw.dataset.columns.length) }),
    },
  } as DatasetFile
}

// rowsOf checks a file's rows the way the form does: whole rows of plain values, within the size a
// table dataset may be. A cell that is an object is not a value a grid can show.
function rowsOf(value: unknown, columns: number): unknown[][] {
  if (!Array.isArray(value)) throw new Error('a table dataset\'s rows must be an array')
  if (value.length > 5000) throw new DatasetImportError('datasets.importRowsTooMany')
  return value.map((row) => {
    if (!Array.isArray(row)) throw new Error('a row must be an array')
    if (row.length > 200) throw new DatasetImportError('datasets.importRowsTooWide')
    const cells = row.map((cell) => {
      if (cell === null || typeof cell === 'string' || typeof cell === 'number' || typeof cell === 'boolean') {
        return cell
      }
      throw new Error('a cell must be a string, a number, a boolean or empty')
    })
    // A short row is padded so the grid has a cell under every column.
    while (cells.length < columns) cells.push(null)
    return cells
  })
}

export type MergeMode = 'merge' | 'replace'

// Match local names and anonymous roles recursively; discovery updates schema, not access.
export function mergeColumns(
  current: DatasetColumn[],
  incoming: DatasetColumn[],
  mode: MergeMode,
  source: 'import' | 'discovery' = 'import',
): { columns: (DatasetColumn & { derived?: boolean })[]; added: number; updated: number; kept: number; incompatible: number } {
  if (mode === 'replace') {
    return { columns: incoming, added: incoming.length, updated: 0, kept: 0, incompatible: 0 }
  }
  let added = 0
  let updated = 0
  let kept = 0
  let incompatible = 0
  const close = (column: DatasetColumn): DatasetColumn => ({
    ...column,
    temporal: false,
    filterable: false,
    dimension: false,
    aggregatable: false,
    allowMapKeys: false,
    ...(column.fields !== undefined ? { fields: column.fields.map(close) } : {}),
    ...(column.element ? { element: close(column.element) } : {}),
    ...(column.key ? { key: close(column.key) } : {}),
    ...(column.value ? { value: close(column.value) } : {}),
  })
  const fresh = (column: DatasetColumn, compatible: boolean): DatasetColumn => {
    added += 1
    const node = source === 'discovery' || !compatible ? close(column) : column
    return source === 'discovery' ? withoutExpressions(node) : node
  }
  const withoutExpressions = (column: DatasetColumn): DatasetColumn => ({
    ...column,
    expression: '',
    ...(column.fields !== undefined ? { fields: column.fields.map(withoutExpressions) } : {}),
    ...(column.element ? { element: withoutExpressions(column.element) } : {}),
    ...(column.key ? { key: withoutExpressions(column.key) } : {}),
    ...(column.value ? { value: withoutExpressions(column.value) } : {}),
  })
  const sameTypeOf = (here: DatasetColumn, coming: DatasetColumn) => here.dataType === coming.dataType &&
    (here.dataType !== 'other' || here.nativeType === coming.nativeType)
  const mergeNode = (here: DatasetColumn, coming: DatasetColumn, parentCompatible: boolean): DatasetColumn => {
    updated += 1
    const sameType = sameTypeOf(here, coming)
    const sameKey = coming.dataType !== 'map' || !coming.key || Boolean(here.key && sameTypeOf(here.key, coming.key))
    const compatible = parentCompatible && sameType && sameKey
    if (!sameType || (!sameKey && !here.key)) incompatible += 1
    const node: DatasetColumn = {
      ...(source === 'discovery' ? here : coming),
      name: here.name,
      position: here.position,
      nativeType: coming.nativeType,
      dataType: coming.dataType,
      temporal: compatible ? here.temporal : false,
      filterable: compatible ? here.filterable : false,
      dimension: compatible ? here.dimension : false,
      aggregatable: compatible ? here.aggregatable : false,
      allowMapKeys: compatible
        ? source === 'discovery' ? here.allowMapKeys : here.allowMapKeys ?? coming.allowMapKeys
        : false,
      expression: source === 'discovery' ? here.expression : here.expression || coming.expression,
      format: compatible
        ? source === 'discovery' || Object.keys(here.format ?? {}).length > 0 ? here.format : coming.format
        : coming.format,
      labels: source === 'discovery' ? here.labels : { ...coming.labels, ...here.labels },
      description: source === 'discovery' ? here.description : { ...coming.description, ...here.description },
      tags: source === 'discovery' ? here.tags : here.tags?.length ? here.tags : coming.tags,
    }
    delete node.fields
    delete node.element
    delete node.key
    delete node.value
    if (coming.dataType === 'struct' && (coming.fields !== undefined || (sameType && here.fields !== undefined))) {
      node.fields = mergeList(sameType ? here.fields ?? [] : [], coming.fields ?? [], compatible)
    }
    for (const role of ['element', 'key', 'value'] as const) {
      if (coming.dataType !== (role === 'element' ? 'array' : 'map')) continue
      const existing = sameType ? here[role] : undefined
      const read = coming[role]
      if (existing && read) node[role] = mergeNode(existing, read, compatible)
      else if (read) node[role] = fresh(read, compatible)
      else if (existing) {
        kept += 1
        node[role] = compatible ? existing : close(existing)
      }
    }
    return node
  }
  const mergeList = (existing: DatasetColumn[], reads: DatasetColumn[], compatible = true, top = false): DatasetColumn[] => {
    const byName = new Map(reads.map((column) => [column.name, column]))
    const merged = existing.map((column) => {
      const read = byName.get(column.name)
      byName.delete(column.name)
      // Discovery cannot describe calculated columns or bind children through their expressions.
      if (top && source === 'discovery' && (column.expression || (column as DatasetColumn & { derived?: boolean }).derived)) return column
      if (!read) {
        kept += 1
        return compatible ? column : close(column)
      }
      return mergeNode(column, read, compatible)
    })
    return [...merged, ...byName.values()].map((column, index) =>
      index < merged.length ? column : { ...fresh(column, compatible), position: index },
    )
  }
  const columns = mergeList(current, incoming, true, true)
  return { columns, added, updated, kept, incompatible }
}

interface SectionProps {
  /** The dataset this import fills; null while the editor is creating one. */
  target: { name: string; slug: string } | null
  onApply: (file: DatasetFile, mode: MergeMode) => void
}

// Inside the dataset's own dialog, above the fields it fills: an import is a way of writing this
// form, not a place of its own. Nothing here is written until the dialog is saved.
export function DatasetImportSection({ target, onApply }: SectionProps) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const [text, setText] = useState('')
  const [file, setFile] = useState<DatasetFile | null>(null)
  const [mode, setMode] = useState<MergeMode>('merge')
  const [problem, setProblem] = useState('')

  const read = (pasted: string) => {
    try {
      setFile(parse(pasted))
      setProblem('')
    } catch (err) {
      setFile(null)
      setProblem(err instanceof DatasetImportError ? t(err.key) : err instanceof Error ? err.message : String(err))
    }
  }

  useEffect(() => {
    if (!text.trim()) {
      setFile(null)
      setProblem('')
      return
    }
    const timer = window.setTimeout(() => read(text), 320)
    return () => window.clearTimeout(timer)
  }, [text])

  return (
    <section className="dataset-import">
      <button
        type="button"
        className="dataset-import-toggle"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        {t('datasets.importFromFile')}
      </button>

      {open ? (
        <div className="dataset-import-body">
          <label className="dataset-port-file">
            <input
              type="file"
              accept="application/json,.json"
              onChange={(event) => {
                const chosen = event.target.files?.[0]
                if (!chosen) return
                void chosen.text().then((content) => {
                  setText(content)
                  read(content)
                })
              }}
            />
            <span>{t('datasets.importChoose')}</span>
          </label>

          <div
            className="dataset-port-editor"
            style={{ border: '1px solid rgb(0 0 0 / 0.16)', borderRadius: 8 }}
          >
            <Editor
              height="150px"
              language="json"
              theme={document.documentElement.dataset.theme === 'dark' ? 'vs-dark' : 'light'}
              value={text}
              onChange={(next) => {
                setText(next ?? '')
                setFile(null)
                setProblem('')
              }}
              options={{
                placeholder: t('datasets.importPasteHint'),
                minimap: { enabled: false },
                fontSize: 12,
                lineNumbers: 'on',
                lineNumbersMinChars: 3,
                glyphMargin: false,
                wordWrap: 'on',
                scrollBeyondLastLine: false,
                renderLineHighlight: 'line',
                folding: true,
                overviewRulerLanes: 0,
                padding: { top: 8, bottom: 8 },
                automaticLayout: true,
              }}
            />
          </div>

          {file ? (
            <>
              <p className="field-hint">
                {t('datasets.importFileSummary', {
                  columns: file.dataset.columns.length,
                  measures: file.dataset.measures.length,
                })}
                {target && file.dataset.slug && file.dataset.slug !== target.slug
                  ? ` ${t('datasets.importSlugIgnored', { slug: file.dataset.slug, here: target.slug })}`
                  : ''}
              </p>
              <div className="dataset-import-modes">
                <label className="dataset-port-overwrite">
                  <input
                    type="radio"
                    checked={mode === 'merge'}
                    onChange={() => setMode('merge')}
                  />
                  <span>{t('datasets.importMerge')}</span>
                </label>
                <label className="dataset-port-overwrite">
                  <input
                    type="radio"
                    checked={mode === 'replace'}
                    onChange={() => setMode('replace')}
                  />
                  <span>{t('datasets.importReplace')}</span>
                </label>
              </div>
              <div className="dataset-import-actions">
                <Button
                  variant="secondary"
                  size="sm"
                  onClick={() => {
                    const chosen = file
                    onApply(chosen, mode)
                    setOpen(false)
                    setText('')
                    setFile(null)
                  }}
                >
                  {t('datasets.importApply')}
                </Button>
              </div>
            </>
          ) : null}
          {file && file.dataset.measures.length === 0 ? (
            <p className="field-hint">{t('datasets.importNoMeasures')}</p>
          ) : null}
          {problem ? <p className="field-error" role="alert">{problem}</p> : null}
        </div>
      ) : null}
    </section>
  )
}
