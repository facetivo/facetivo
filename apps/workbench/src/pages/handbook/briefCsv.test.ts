import { expect, it } from 'vitest'
import { buildImportRows, initialMapping, parseBriefCSV } from './briefCsv'

it('maps bilingual columns, keeps multiline quoted text and reports physical row numbers', () => {
  const csv = parseBriefCSV('\uFEFF标题,content,scope,生效日期,unused\r\n"Revenue, November","One\r\nTwo ""quotes""",华东,2026-11-01,skip\r\n\r\nSecond,Next,,,\r\n')!
  expect(csv.rows.map(({ line }) => line)).toEqual([2, 5])
  const rows = buildImportRows(csv, initialMapping(csv.headers), false)
  expect(rows[0]).toEqual({ title: 'Revenue, November', body: 'One\nTwo "quotes"', source: '', applicability: '华东',
    effectiveFrom: '2026-11-01', effectiveUntil: '', published: false })
  expect(rows[1]).toMatchObject({ title: 'Second', body: 'Next', effectiveFrom: '' })
})

it('rejects ambiguous quotes and leaves unknown headers unmapped', () => {
  expect(parseBriefCSV('title,body\nSettlement,"forgot')).toBeNull()
  expect(parseBriefCSV('title,body\nSettlement,"body"tail')).toBeNull()
  expect(parseBriefCSV('title,body\nSettlement,forgot"')).toBeNull()
  expect(initialMapping(['column a', 'column b'])).toMatchObject({ title: '', body: '' })
})
