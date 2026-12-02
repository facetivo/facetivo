import { useEffect, useRef, useState } from 'react'
import type { DatasetColumn } from '../../../types'
import { IconButton } from '../../ui'
import { CloseIcon, PlusIcon, UploadIcon } from '../../icons'
import { useI18n } from '@console/i18n'
import { coerceCell, decodeText, inferType, parseTable } from '../transfer/delimited'

/**
 * The rows of a table dataset, edited in place.
 *
 * A table dataset is rows the platform keeps — an enumeration or a mapping, small by construction —
 * so the grid edits the whole content and a save replaces it. There is no paging and no server round
 * trip per cell: the limits the server enforces are the reason this can be one component.
 *
 * Rows can also arrive as a file or as a block copied from a spreadsheet. Both are parsed here and
 * only ever become cell text: what a column accepts is decided by its type, the same way a typed
 * value is.
 */
export function TableGrid({
  columns,
  rows,
  onChange,
  onColumns,
  disabled,
}: {
  columns: DatasetColumn[]
  rows: unknown[][]
  onChange: (rows: unknown[][]) => void
  /** Called when an imported header named the columns, because the table had none to receive it. */
  onColumns?: (columns: DatasetColumn[]) => void
  disabled?: boolean
}) {
  const { t } = useI18n()
  const fileInput = useRef<HTMLInputElement>(null)
  const fileReadRef = useRef(0)
  useEffect(() => {
    fileReadRef.current += 1
    return () => { fileReadRef.current += 1 }
  }, [disabled])
  // Where a paste lands: the cell that was last focused, or the first one.
  const [cursor, setCursor] = useState({ row: 0, column: 0 })
  const [notice, setNotice] = useState('')

  const show = (value: unknown): string => {
    if (value === null || value === undefined) return ''
    if (typeof value === 'boolean') return value ? 'true' : 'false'
    return String(value)
  }


  const setCell = (row: number, column: number, text: string) => {
    const next = rows.map((cells, index) => (index === row ? [...cells] : cells))
    while (next[row].length < columns.length) next[row].push(null)
    next[row][column] = coerceCell(columns[column].dataType, text)
    onChange(next)
  }

  const addColumn = () => {
    const taken = new Set(columns.map((column) => column.name))
    let index = columns.length + 1
    while (taken.has(`column_${index}`)) index += 1
    onColumns?.([
      ...columns,
      {
        name: `column_${index}`,
        nativeType: 'text',
        dataType: 'text',
        expression: '',
        temporal: false,
        filterable: true,
        dimension: true,
        aggregatable: false,
        format: {},
        description: {},
        position: columns.length,
      },
    ])
  }

  // A name is written as it is typed, but an empty one is not a name: leaving the field restores what
  // it was, so a half-finished edit cannot be saved as a column called "".
  const [draft, setDraft] = useState<{ index: number; value: string } | null>(null)
  const rename = (index: number, value: string) =>
    onColumns?.(columns.map((column, at) => (at === index ? { ...column, name: value } : column)))
  const commitName = (index: number) => {
    if (draft && draft.index === index && draft.value.trim() === '') {
      rename(index, columns[index].name)
    }
    setDraft(null)
  }

  const addRow = () => onChange([...rows, columns.map(() => null)])
  const removeRow = (row: number) => onChange(rows.filter((_, index) => index !== row))

  /**
   * imported puts a parsed block where it belongs: over the whole table for a file, and from the
   * cursor for a paste. A header row names the columns only when there are none yet — replacing a
   * table whose columns a person has already described must not rename them.
   */
  const imported = (cells: string[][], mode: 'replace' | 'fill') => {
    if (cells.length === 0) {
      setNotice(t('datasets.importEmpty'))
      return
    }
    let body = cells
    let target = columns
    if (columns.length === 0) {
      const header = cells[0]
      const created = header.map((name, index) => blankColumn(name, cells.slice(1), index))
      onColumns?.(created)
      target = created
      body = cells.slice(1)
    }
    if (mode === 'replace') {
      onChange(body.map((row) => target.map((column, index) => coerceCell(column.dataType, row[index] ?? ''))))
      setNotice('')
      return
    }
    const next = rows.map((cells) => [...cells])
    body.forEach((line, rowIndex) => {
      const at = cursor.row + rowIndex
      while (next.length <= at) next.push(target.map(() => null))
      while (next[at].length < target.length) next[at].push(null)
      line.forEach((text, columnIndex) => {
        const slot = cursor.column + columnIndex
        if (slot < target.length) next[at][slot] = coerceCell(target[slot].dataType, text)
      })
    })
    onChange(next)
    setNotice('')
  }

  const takeFile = async (file: File) => {
    if (disabled) return
    const request = ++fileReadRef.current
    try {
      const bytes = await file.arrayBuffer()
      if (request !== fileReadRef.current) return
      imported(parseTable(decodeText(bytes)), 'replace')
    } catch {
      if (request === fileReadRef.current) setNotice(t('error.validationFailed'))
    }
  }

  const filePicker = (
    <>
      <IconButton
        label={t('datasets.importCsv')}
        onClick={() => fileInput.current?.click()}
        disabled={disabled}
      >
        <UploadIcon size={15} />
      </IconButton>
      <input
        ref={fileInput}
        type="file"
        accept=".csv,.tsv,.txt,text/csv,text/plain"
        disabled={disabled}
        hidden
        onChange={(event) => {
          const file = event.target.files?.[0]
          if (file) void takeFile(file)
          event.target.value = ''
        }}
      />
    </>
  )

  if (columns.length === 0) {
    return (
      <div className="dataset-toolbar">
        <span className="muted">{t('datasets.gridNeedsColumns')}</span>
        <span className="dataset-toolbar-actions">
          <IconButton label={t('datasets.gridAddColumn')} onClick={addColumn} disabled={disabled}>
            <PlusIcon size={15} />
          </IconButton>
          {filePicker}
        </span>
      </div>
    )
  }

  return (
    <div className="table-card dataset-grid">
      <div className="dataset-toolbar">
        <span className="muted">
          {t('datasets.gridRows', { count: String(rows.length) })}
          {notice ? ` · ${notice}` : ''}
        </span>
        <span className="dataset-toolbar-actions">{filePicker}</span>
      </div>
      <div
        className="table-scroll"
        onPaste={(event) => {
          if (disabled) return
          const text = event.clipboardData.getData('text/plain')
          // A single value is a paste into one cell, and the cell's own handler takes it.
          if (!text.includes('\t') && !text.includes('\n') && !text.includes(',')) return
          event.preventDefault()
          imported(parseTable(text), 'fill')
        }}
      >
        <table className="table table-columns table-rows">
          <thead>
            <tr>
              <th className="col-flag">#</th>
              {columns.map((column, index) => (
                <th
                  key={index}
                  style={{ width: `calc((100% - 4.35rem) / ${Math.max(columns.length, 1)})` }}
                >
                  <input
                    className="cell-input header-input"
                    value={draft?.index === index ? draft.value : column.name}
                    disabled={disabled}
                    aria-label={t('datasets.columnName')}
                    onFocus={() => setDraft({ index, value: column.name })}
                    onChange={(event) => {
                      setDraft({ index, value: event.target.value })
                      if (event.target.value.trim() !== '') rename(index, event.target.value)
                    }}
                    onBlur={() => commitName(index)}
                  />
                </th>
              ))}
              <th className="col-action">
                <IconButton label={t('datasets.gridAddColumn')} onClick={addColumn} disabled={disabled}>
                  <PlusIcon size={13} />
                </IconButton>
              </th>
            </tr>
          </thead>
          <tbody>
            {rows.map((cells, row) => (
              <tr key={row}>
                <td className="col-flag">{row + 1}</td>
                {columns.map((column, index) => (
                  <td key={column.name || index}>
                    <input
                      className="cell-input"
                      value={show(cells[index])}
                      disabled={disabled}
                      placeholder={column.dataType === 'number' ? '0' : ''}
                      onFocus={() => setCursor({ row, column: index })}
                      onChange={(event) => setCell(row, index, event.target.value)}
                    />
                  </td>
                ))}
                <td className="col-action">
                  <IconButton
                    label={t('datasets.gridRemoveRowLabel')}
                    className="row-action"
                    onClick={() => removeRow(row)}
                    disabled={disabled}
                  >
                    <CloseIcon size={13} />
                  </IconButton>
                </td>
              </tr>
            ))}
            <tr>
              <td colSpan={columns.length + 2} className="table-add-cell">
                <button
                  type="button"
                  className="table-add"
                  onClick={addRow}
                  disabled={disabled}
                >
                  <PlusIcon size={13} />
                  {t('datasets.gridAddRow')}
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  )
}

/** blankColumn is a column proposed by an imported header: a name, and the kind its values look like. */
function blankColumn(name: string, body: string[][], position: number): DatasetColumn {
  const samples = body.map((row) => row[position] ?? '')
  const type = inferType(samples)
  return {
    name: (name.trim() || `column_${position + 1}`).replace(/\s+/g, '_'),
    nativeType: type,
    dataType: type,
    expression: '',
    temporal: type === 'date' || type === 'instant',
    filterable: true,
    dimension: true,
    aggregatable: type === 'number',
    format: {},
    description: {},
    position,
  }
}
