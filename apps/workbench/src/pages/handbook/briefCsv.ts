import type { BriefImportInput } from '@console/types'
import type { MessageKey } from '@console/i18n'

type ImportField = Exclude<keyof BriefImportInput['rows'][number], 'published'>

export const briefCSVFields: { key: ImportField; label: MessageKey; aliases: string[]; required?: boolean }[] = [
  { key: 'title', label: 'presets.name', aliases: ['name', '标题', '名称'], required: true },
  { key: 'body', label: 'presets.body', aliases: ['text', 'content', '正文', '内容'], required: true },
  { key: 'source', label: 'handbook.source', aliases: ['url', '来源', '出处'] },
  { key: 'applicability', label: 'handbook.applicability', aliases: ['scope', 'applies when', '适用范围', '适用场景'] },
  { key: 'effectiveFrom', label: 'handbook.effectiveFrom', aliases: ['start date', '生效日期', '生效时间'] },
  { key: 'effectiveUntil', label: 'handbook.effectiveUntil', aliases: ['end date', '失效日期', '结束日期'] },
]

export type BriefCSVMapping = Record<ImportField, string>
export type CSV = { headers: string[]; rows: { line: number; cells: string[] }[] }

export function parseBriefCSV(text: string): CSV | null {
  const document = text.replace(/^\uFEFF/, '')
  const entries: CSV['rows'] = []
  let cells: string[] = []
  let cell = ''
  let state: 'unquoted' | 'quoted' | 'closed' = 'unquoted'
  let line = 1
  let rowLine = line
  const endCell = () => { cells.push(cell); cell = ''; state = 'unquoted' }
  const endRow = () => {
    endCell()
    if (cells.some((value) => value.trim())) entries.push({ line: rowLine, cells })
    cells = []
  }
  for (let offset = 0; offset < document.length; offset++) {
    const char = document[offset]
    if (state === 'quoted') {
      if (char === '"') {
        if (document[offset + 1] === '"') { cell += char; offset++ }
        else state = 'closed'
      } else {
        if (char === '\r' && document[offset + 1] === '\n') continue
        if (char === '\n' || char === '\r') line++
        cell += char === '\r' ? '\n' : char
      }
      continue
    }
    if (char === ',') endCell()
    else if (char === '\r' || char === '\n') {
      endRow()
      if (char === '\r' && document[offset + 1] === '\n') offset++
      rowLine = ++line
    } else if (state === 'closed') return null
    else if (char === '"') {
      if (cell) return null
      state = 'quoted'
    } else cell += char
  }
  if (state === 'quoted') return null
  endRow()
  const first = entries.shift()
  return { headers: first?.cells.map((value) => value.trim()) ?? [], rows: entries }
}

const cleanHeader = (value: string) => value.toLowerCase().replace(/[\s_-]/g, '')

export function initialMapping(headers: string[]): BriefCSVMapping {
  const normalized = headers.map(cleanHeader)
  return Object.fromEntries(briefCSVFields.map(({ key, aliases }) => {
    const exact = normalized.indexOf(cleanHeader(key))
    const index = exact >= 0 ? exact : normalized.findIndex((one) => aliases.some((alias) => cleanHeader(alias) === one))
    return [key, index < 0 ? '' : String(index)]
  })) as BriefCSVMapping
}

export function buildImportRows(source: CSV, mapping: BriefCSVMapping, published: boolean): BriefImportInput['rows'] {
  const at = (cells: string[], key: ImportField) => mapping[key] === '' ? '' : cells[Number(mapping[key])] ?? ''
  return source.rows.map(({ cells }) => ({
    title: at(cells, 'title'), body: at(cells, 'body'), source: at(cells, 'source'), applicability: at(cells, 'applicability'),
    effectiveFrom: at(cells, 'effectiveFrom'), effectiveUntil: at(cells, 'effectiveUntil'), published,
  }))
}
