import { useEffect, useState } from 'react'
import Editor from '@monaco-editor/react'
import type { Dataset, DatasetColumn, DatasetKind, DatasetMeasure } from '@console/types'
import { useI18n } from '@console/i18n'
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

export function parse(text: string): DatasetFile {
  const raw = JSON.parse(text) as Partial<DatasetFile>
  if (raw.kind !== FILE_KIND || !raw.dataset) {
    throw new Error('not a dataset file')
  }
  if (!raw.dataset.name || !Array.isArray(raw.dataset.columns)) {
    throw new Error('a dataset file needs a name and columns')
  }
  return raw as DatasetFile
}

export type MergeMode = 'merge' | 'replace'

// Merge preserves existing semantics, permissions and unmentioned columns; replace uses the input.
// Missing joinable defaults to false, independently of other flags.
export function mergeColumns(
  current: DatasetColumn[],
  incoming: DatasetColumn[],
  mode: MergeMode,
): { columns: DatasetColumn[]; added: number; updated: number; kept: number } {
  incoming = incoming.map((one) => ({ ...one, joinable: one.joinable ?? false }))
  if (mode === 'replace') {
    return { columns: incoming, added: incoming.length, updated: 0, kept: 0 }
  }
  const byName = new Map(
    current.map((one) => [one.name, { ...one, joinable: one.joinable ?? false }]),
  )
  const merged: DatasetColumn[] = []
  let added = 0
  let updated = 0
  for (const coming of incoming) {
    const here = byName.get(coming.name)
    if (!here) {
      merged.push(coming)
      added += 1
      continue
    }
    byName.delete(coming.name)
    updated += 1
    merged.push({
      ...coming,
      // The file owns the name and the storage type; this row owns what the column means.
      temporal: here.temporal,
      filterable: here.filterable,
      joinable: here.joinable,
      dimension: here.dimension,
      aggregatable: here.aggregatable,
      allowMapKeys: here.allowMapKeys ?? coming.allowMapKeys,
      expression: here.expression || coming.expression,
      format: Object.keys(here.format ?? {}).length > 0 ? here.format : coming.format,
      labels: Object.keys(here.labels ?? {}).length > 0 ? here.labels : coming.labels,
      description:
        Object.keys(here.description ?? {}).length > 0 ? here.description : coming.description,
      tags: here.tags?.length ? here.tags : coming.tags,
    })
  }
  // Columns the file does not mention stay: a file is not a statement that the rest is wrong.
  return { columns: [...merged, ...byName.values()], added, updated, kept: byName.size }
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
      setProblem(err instanceof Error ? err.message : String(err))
    }
  }

  useEffect(() => {
    if (!text.trim()) return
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
              onChange={(next) => setText(next ?? '')}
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
          {problem ? <p className="field-error">{problem}</p> : null}
        </div>
      ) : null}
    </section>
  )
}
