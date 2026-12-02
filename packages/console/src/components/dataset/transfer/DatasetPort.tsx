import { useCallback, useEffect, useRef, useState } from 'react'
import Editor from '@monaco-editor/react'
import type { Dataset, DatasetColumn, DatasetKind, DatasetMeasure, DatasetResultMode } from '@console/types'
import { useI18n } from '@console/i18n'
import type { MessageKey } from '@console/i18n'
import { Button } from '@console/components/ui'
import { expressionProblem, nameProblem } from '../../../lib/validation'

// A dataset travels as a file: what it means, and nothing about where this deployment reads it.
//
// The import happens inside one dataset's own dialog, so "what does importing do" always has one
// answer — it fills the row in front of you. The file's slug is ignored, its connection does not
// exist here, and its access policy (enabled, restricted, grants) stays here. The file carries
// meaning: columns, measures, the result policy, and a virtual dataset's query.

const FILE_KIND = 'facetivo.dataset/1'

export interface DatasetFile {
  kind: string
  exportedAt: string
  dataset: {
    slug: string
    name: string
    description: string
    kind: DatasetKind
    resultMode?: DatasetResultMode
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
      ...(full.resultMode === 'aggregate' ? { resultMode: full.resultMode } : {}),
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
  constructor(readonly key: MessageKey, readonly field = '') {
    super(field ? `${field}: ${key}` : key)
  }
}

function recordOf(value: unknown, field: string): Record<string, unknown> {
  if (!value || typeof value !== 'object' || Array.isArray(value)) {
    throw new DatasetImportError('error.validationFailed', field)
  }
  return value as Record<string, unknown>
}

function stringOf(value: unknown, field: string, fallback = ''): string {
  if (value === undefined) return fallback
  if (typeof value !== 'string') throw new DatasetImportError('error.validationFailed', field)
  return value
}

function contentOf(value: unknown, field: string): Record<string, string> {
  if (value === undefined || value === null) return {}
  const content = recordOf(value, field)
  for (const text of Object.values(content)) {
    if (typeof text !== 'string') throw new DatasetImportError('error.validationFailed', field)
  }
  return content as Record<string, string>
}

function tagsOf(value: unknown, field: string): string[] {
  if (value === undefined || value === null) return []
  if (!Array.isArray(value) || value.some((tag) => typeof tag !== 'string')) {
    throw new DatasetImportError('error.validationFailed', field)
  }
  return value
}

function positionOf(value: unknown, field: string): number {
  if (value === undefined) return 0
  if (typeof value !== 'number' || !Number.isSafeInteger(value) || value < 0) {
    throw new DatasetImportError('error.validationFailed', field)
  }
  return value
}

export function parse(text: string): DatasetFile {
  let decoded: unknown
  try {
    decoded = JSON.parse(text)
  } catch {
    throw new DatasetImportError('error.validationFailed', 'JSON')
  }
  const raw = recordOf(decoded, 'JSON')
  if (raw.kind !== FILE_KIND) throw new DatasetImportError('error.validationFailed', 'kind')
  const dataset = recordOf(raw.dataset, 'dataset')
  const name = stringOf(dataset.name, 'dataset.name')
  if (!name.trim()) throw new DatasetImportError('validation.nameRequired', 'dataset.name')
  if (!Array.isArray(dataset.columns)) throw new DatasetImportError('error.validationFailed', 'dataset.columns')
  if (dataset.columns.length > 4096) throw new DatasetImportError('datasets.importSchemaNodes')
  const kind = stringOf(dataset.kind, 'dataset.kind', 'physical')
  if (kind !== 'physical' && kind !== 'virtual' && kind !== 'table') {
    throw new DatasetImportError('error.validationFailed', 'dataset.kind')
  }
  if (kind === 'table' && dataset.columns.length > 200) throw new DatasetImportError('datasets.importRowsTooWide')
  let nodes = 0
  const columnOf = (value: unknown, field: string, depth = 1, anonymous = false): DatasetColumn => {
    if (depth > 64) throw new DatasetImportError('datasets.importSchemaDepth')
    if (++nodes > 4096) throw new DatasetImportError('datasets.importSchemaNodes')
    const node = recordOf(value, field)
    const name = stringOf(node.name, `${field}.name`).trim()
    if (anonymous && name) throw new DatasetImportError('datasets.importSchemaAnonymous', field)
    if (!anonymous) {
      const problem = nameProblem(name)
      if (problem) throw new DatasetImportError(problem, `${field}.name`)
    }
    const dataType = stringOf(node.dataType, `${field}.dataType`).trim()
    if (!['text', 'number', 'boolean', 'date', 'time', 'datetime', 'instant', 'struct', 'array', 'map',
      'json', 'bitmap', 'hll', 'percentile', 'other'].includes(dataType) && !/^map<[^<>]+>$/.test(dataType)) {
      throw new DatasetImportError('error.validationFailed', `${field}.dataType`)
    }
    const expression = stringOf(node.expression, `${field}.expression`)
    if (depth > 1 && expression.trim()) throw new DatasetImportError('datasets.importSchemaExpression', field)
    const flag = (key: string) => {
      if (node[key] === undefined) return false
      if (typeof node[key] !== 'boolean') throw new DatasetImportError('error.validationFailed', `${field}.${key}`)
      return node[key] as boolean
    }
    const column: DatasetColumn = {
      name,
      dataType,
      nativeType: stringOf(node.nativeType, `${field}.nativeType`),
      expression,
      temporal: flag('temporal'),
      filterable: flag('filterable'),
      dimension: flag('dimension'),
      aggregatable: flag('aggregatable'),
      allowMapKeys: flag('allowMapKeys'),
      format: node.format === undefined || node.format === null ? {} : recordOf(node.format, `${field}.format`),
      description: contentOf(node.description, `${field}.description`),
      labels: contentOf(node.labels, `${field}.labels`),
      tags: tagsOf(node.tags, `${field}.tags`),
      position: positionOf(node.position, `${field}.position`),
    }
    if (node.fields !== undefined) {
      if (!Array.isArray(node.fields) || dataType !== 'struct' || !node.fields.length) {
        throw new DatasetImportError('error.validationFailed', `${field}.fields`)
      }
      if (node.fields.length > 4096 - nodes) throw new DatasetImportError('datasets.importSchemaNodes')
      column.fields = node.fields.map((child, index) => columnOf(child, `${field}.fields[${index}]`, depth + 1))
      uniqueNames(column.fields, `${field}.fields`)
    }
    for (const role of ['element', 'key', 'value'] as const) {
      if (node[role] === undefined) continue
      if (dataType !== (role === 'element' ? 'array' : 'map')) {
        throw new DatasetImportError('error.validationFailed', `${field}.${role}`)
      }
      column[role] = columnOf(node[role], `${field}.${role}`, depth + 1, true)
    }
    if (dataType === 'map' && Boolean(column.key) !== Boolean(column.value)) {
      throw new DatasetImportError('error.validationFailed', field)
    }
    return column
  }
  const columns = dataset.columns.map((column, index) => columnOf(column, `dataset.columns[${index}]`))
  uniqueNames(columns, 'dataset.columns')
  if (dataset.measures !== undefined && !Array.isArray(dataset.measures)) {
    throw new DatasetImportError('error.validationFailed', 'dataset.measures')
  }
  const measures = ((dataset.measures ?? []) as unknown[]).map((value, index): DatasetMeasure => {
    const field = `dataset.measures[${index}]`
    const measure = recordOf(value, field)
    const name = stringOf(measure.name, `${field}.name`).trim()
    const expression = stringOf(measure.expression, `${field}.expression`)
    const problem = nameProblem(name) || expressionProblem(expression)
    if (problem) throw new DatasetImportError(problem, field)
    return {
      name, expression,
      description: contentOf(measure.description, `${field}.description`),
      labels: contentOf(measure.labels, `${field}.labels`),
      tags: tagsOf(measure.tags, `${field}.tags`),
      position: positionOf(measure.position, `${field}.position`),
    }
  })
  uniqueNames(measures, 'dataset.measures')
  const resultMode = dataset.resultMode
  if (resultMode !== undefined && resultMode !== 'detail' && resultMode !== 'aggregate') {
    throw new DatasetImportError('error.validationFailed', 'dataset.resultMode')
  }
  return {
    kind: FILE_KIND,
    exportedAt: stringOf(raw.exportedAt, 'exportedAt'),
    dataset: {
      slug: stringOf(dataset.slug, 'dataset.slug'),
      name,
      description: stringOf(dataset.description, 'dataset.description'),
      kind,
      ...(resultMode ? { resultMode } : {}),
      statement: stringOf(dataset.statement, 'dataset.statement'),
      defaultLocale: stringOf(dataset.defaultLocale, 'dataset.defaultLocale'),
      columns,
      measures,
      ...(dataset.rows === undefined ? {} : { rows: rowsOf(dataset.rows, columns.length) }),
    },
  }
}

function uniqueNames(values: { name: string }[], field: string) {
  const seen = new Set<string>()
  for (const value of values) {
    const name = value.name.toLowerCase()
    if (seen.has(name)) throw new DatasetImportError('validation.nameTaken', field)
    seen.add(name)
  }
}

function rowsOf(value: unknown, columns: number): unknown[][] {
  if (!Array.isArray(value)) throw new DatasetImportError('error.validationFailed', 'dataset.rows')
  if (value.length > 5000) throw new DatasetImportError('datasets.importRowsTooMany')
  if (columns > 200) throw new DatasetImportError('datasets.importRowsTooWide')
  return value.map((row, index) => {
    const field = `dataset.rows[${index}]`
    if (!Array.isArray(row)) throw new DatasetImportError('error.validationFailed', field)
    if (row.length > 200) throw new DatasetImportError('datasets.importRowsTooWide')
    if (row.length > columns) throw new DatasetImportError('error.validationFailed', field)
    const cells = row.map((cell) => {
      if (cell === null || typeof cell === 'string' || typeof cell === 'boolean' ||
        (typeof cell === 'number' && Number.isFinite(cell))) return cell
      throw new DatasetImportError('error.validationFailed', field)
    })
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
  disabled?: boolean
}

// Inside the dataset's own dialog, above the fields it fills: an import is a way of writing this
// form, not a place of its own. Nothing here is written until the dialog is saved.
export function DatasetImportSection({ target, onApply, disabled = false }: SectionProps) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const [text, setText] = useState('')
  const [file, setFile] = useState<DatasetFile | null>(null)
  const [mode, setMode] = useState<MergeMode>('merge')
  const [problem, setProblem] = useState('')
  const fileReadRef = useRef(0)

  useEffect(() => {
    fileReadRef.current += 1
    return () => { fileReadRef.current += 1 }
  }, [disabled])

  const read = useCallback((pasted: string) => {
    try {
      setFile(parse(pasted))
      setProblem('')
    } catch (err) {
      setFile(null)
      setProblem(err instanceof DatasetImportError
        ? `${err.field ? `${err.field}: ` : ''}${t(err.key)}` : t('error.validationFailed'))
    }
  }, [t])

  useEffect(() => {
    if (!text.trim()) {
      setFile(null)
      setProblem('')
      return
    }
    const timer = window.setTimeout(() => read(text), 320)
    return () => window.clearTimeout(timer)
  }, [text, read])

  return (
    <section className="dataset-import">
      <button
        type="button"
        className="dataset-import-toggle"
        disabled={disabled}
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
              disabled={disabled}
              onChange={(event) => {
                const chosen = event.target.files?.[0]
                if (!chosen || disabled) return
                const request = ++fileReadRef.current
                event.target.value = ''
                setFile(null)
                void chosen.text().then((content) => {
                  if (request !== fileReadRef.current) return
                  setText(content)
                  read(content)
                }).catch(() => {
                  if (request === fileReadRef.current) setProblem(t('error.validationFailed'))
                })
              }}
            />
            <span>{t('datasets.importChoose')}</span>
          </label>

          <p className="field-hint">{t('datasets.saveNotice')}</p>
          <div className="sql-editor">
            <Editor
              height="150px"
              language="json"
              theme={document.documentElement.dataset.theme === 'dark' ? 'vs-dark' : 'light'}
              value={text}
              onChange={(next) => {
                if (disabled) return
                fileReadRef.current += 1
                setText(next ?? '')
                setFile(null)
                setProblem('')
              }}
              options={{
                readOnly: disabled,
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
                    disabled={disabled}
                    checked={mode === 'merge'}
                    onChange={() => setMode('merge')}
                  />
                  <span>{t('datasets.importMerge')}</span>
                </label>
                <label className="dataset-port-overwrite">
                  <input
                    type="radio"
                    disabled={disabled}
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
                  disabled={disabled}
                  onClick={() => {
                    if (disabled) return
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
