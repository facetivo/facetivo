import { beforeEach, describe, expect, it } from 'vitest'
import type { DashboardBody, DashboardFilter, DashboardPanel } from '@console/types'
import { dashboardDrafts } from '../../../state/dashboardDraft'
import { buildQuestion, DISTINCT_COUNT, emptyForm, figure, isDashboardBody, panelFilters, parseDashboardBody, readPanelForm } from './dashboard'

const panel: DashboardPanel = { id: 'one', x: 0, y: 0, w: 6, h: 7, dataset: 'orders',
  question: { select: [{ key: 'amount', expr: { kind: 'column', name: 'amount' } }] }, viz: { kind: 'number' } }
const body: DashboardBody = { grid: { columns: 12, rowHeight: 32, gap: 12 }, panels: [panel], filterRows: [{ filters: [] }], links: [] }

beforeEach(() => { dashboardDrafts.setReader(''); sessionStorage.clear(); dashboardDrafts.clear('', 'test'); dashboardDrafts.clear('group', 'test') })

describe('dashboard external input validation', () => {
  it('accepts the complete internal shape and fills optional grid, filters and links', () => {
    expect(isDashboardBody(body)).toBe(true)
    expect(parseDashboardBody({ panels: [] })).toMatchObject({ grid: { columns: 12 }, links: [], filterRows: [{ filters: [] }] })
  })

  it.each([
    { panels: [null] }, { panels: [{ ...panel, viz: null }] }, { panels: [{ ...panel, viz: { kind: 'unknown' } }] },
    { panels: [{ ...panel, question: { select: [null] } }] }, { panels: [{ ...panel, question: { select: [{ key: 'amount', expr: null }] } }] },
    { panels: [{ ...panel, x: '0' }] }, { panels: [{ ...panel, h: 0 }] }, { panels: [{ ...panel, filters: [null] }] },
    { panels: [{ ...panel, title: 2 }] }, { panels: [{ ...panel, labels: { amount: [] } }] },
    { panels: [{ ...panel, format: { decimals: '2' } }] }, { panels: [{ ...panel, timezone: 'invalid' }] },
    { panels: [panel, panel] }, { panels: [panel], filterRows: [null] },
    { panels: [panel], filterRows: [{ filters: [{ id: 'abcd', slot: null, kind: 'text' }] }] },
    { panels: [panel], links: [{ from: { panel: 'gone', field: 'amount' }, to: { filter: 'abcd' } }] },
    { panels: [panel], grid: { columns: 12, rowHeight: 0, gap: 12 } },
    { panels: [{ ...panel, sql: 'select 1' }] },
  ])('rejects corrupt shapes before unvalidated JSON reaches rendering', (bad) => {
    expect(isDashboardBody(bad)).toBe(false)
    expect(() => parseDashboardBody(bad)).toThrow()
  })

  it('normalizes server viz.type and null names on unnamed filters', () => {
    const external = { panels: [{ ...panel, viz: { type: 'table' } }], filters: [{ id: 'abcd', slot: { field: 'amount' }, kind: 'number', name: null }] }
    const loaded = parseDashboardBody(external)
    expect(loaded.panels[0].viz.kind).toBe('table')
    expect(loaded.filterRows?.[0].filters[0].name).toBeUndefined()
  })

  it('validates numeric filter operators and link endpoints', () => {
    const filter: DashboardFilter = { id: 'abcd', kind: 'number', slot: { field: 'amount' }, op: 'gte' }
    expect(isDashboardBody({ ...body, filters: [filter] })).toBe(true)
    expect(isDashboardBody({ ...body, filters: [{ ...filter, op: 'contains' }] })).toBe(false)
  })
})

describe('filter and chart editing semantics', () => {
  it('numeric and text operators do not silently become in, and SQL does not receive ineffective global conditions', () => {
    const filters: DashboardFilter[] = [
      { id: 'abcd', kind: 'number', slot: { field: 'amount' }, op: 'gte' },
      { id: 'efgh', kind: 'text', slot: { field: 'region' }, op: 'not_in' },
    ]
    expect(panelFilters(panel, filters, { abcd: ['12'], efgh: ['A', 'B'] })).toEqual([
      { field: 'amount', op: 'gte', values: ['12'] }, { field: 'region', op: 'not_in', values: ['A', 'B'] },
    ])
    expect(panelFilters({ ...panel, sql: 'select 1' }, filters, { abcd: ['12'] })).toEqual([])
  })

  it('scatter axes use the same keys after saving and reopening while questions retain raw columns', () => {
    const form = { ...emptyForm('orders'), kind: 'scatter' as const, measures: ['col:amount', 'col:cost'] }
    const viz = figure(form)
    expect(viz).toEqual({ kind: 'scatter', x: 'amount', y: 'cost' })
    const question = buildQuestion(form)
    expect(question).not.toHaveProperty('group')
    expect(readPanelForm({ ...panel, viz, question }).measures).toEqual(form.measures)
  })

  it('does not sort by hidden rows excluded by the current chart', () => {
    const form = { ...emptyForm('orders'), kind: 'scatter' as const, rows: ['old@month'], measures: ['col:amount', 'col:cost'] }
    expect(buildQuestion(form)).not.toHaveProperty('order')
  })

  it('saves and reopens distinct counts in both measures and sort order', () => {
    const measure = `${DISTINCT_COUNT}:customer`
    const form = { ...emptyForm('orders'), kind: 'bar' as const, rows: ['region'], measures: [measure],
      order: { by: measure, desc: true } }
    const question = buildQuestion(form)
    const expression = { kind: 'call', fn: 'count', distinct: true, args: [{ kind: 'column', name: 'customer' }] }
    expect(question).toMatchObject({
      select: [{ key: 'region' }, { key: 'count_distinct_customer', expr: expression }],
      order: [{ expr: expression, desc: true }],
    })
    const stored = { ...panel, viz: figure(form), question }
    expect(isDashboardBody({ ...body, panels: [stored] })).toBe(true)
    expect(readPanelForm(stored)).toMatchObject({ measures: form.measures, order: form.order })
  })
})

describe('complete cross-page drafts', () => {
  it('isolates dashboard and panel drafts across account changes and restores only the returning reader', () => {
    dashboardDrafts.setReader('first')
    dashboardDrafts.set('group', 'private', { name: 'Private draft', description: '', body, baseVersion: 1 })
    dashboardDrafts.setPanel('group', 'private', 'one', { form: emptyForm('orders'), link: '' })
    dashboardDrafts.setReader('second')
    expect(dashboardDrafts.get('group', 'private')).toBeNull()
    expect(dashboardDrafts.getPanel('group', 'private', 'one')).toBeNull()
    dashboardDrafts.setReader('first')
    expect(dashboardDrafts.get('group', 'private')?.name).toBe('Private draft')
    expect(dashboardDrafts.getPanel('group', 'private', 'one')).not.toBeNull()
  })
  it('name, description, body and baseVersion are isolated by space and written to sessionStorage', () => {
    const saved = dashboardDrafts.set('', 'test', { name: 'Edited name', description: 'Edited description', body, baseVersion: 3 })
    expect(dashboardDrafts.get('', 'test')).toEqual(saved)
    expect(dashboardDrafts.get('group', 'test')).toBeNull()
    expect(JSON.parse(sessionStorage.getItem('facetivo.dashboard.draft:::test')!)).toMatchObject({ name: 'Edited name', description: 'Edited description', baseVersion: 3 })
  })

  it('edits made while saving are not cleared by old requests, which update only baseVersion', () => {
    const first = dashboardDrafts.set('', 'test', { name: 'First', description: '', body, baseVersion: 3 })
    const second = dashboardDrafts.set('', 'test', { name: 'Newer', description: 'Typing while saving', body, baseVersion: 3 })
    expect(dashboardDrafts.saved('', 'test', first.revision, 4)).toBe(false)
    expect(dashboardDrafts.get('', 'test')).toMatchObject({ ...second, baseVersion: 4 })
    expect(dashboardDrafts.saved('', 'test', second.revision, 5)).toBe(true)
    expect(dashboardDrafts.get('', 'test')).toBeNull()
  })

  it('unapplied Explore forms and links can also be restored across navigation', () => {
    const draft = { form: { ...emptyForm('orders'), title: 'Unsaved panel' }, link: 'abcd' }
    dashboardDrafts.setPanel('', 'test', 'one', draft)
    expect(dashboardDrafts.getPanel('', 'test', 'one')).toEqual(draft)
    dashboardDrafts.clearPanel('', 'test', 'one')
    expect(dashboardDrafts.getPanel('', 'test', 'one')).toBeNull()
  })

  it('restores unapplied Explore SQL source text after refresh', () => {
    const draft = { form: emptyForm('orders'), link: '', source: { mode: 'sql', sql: 'select incomplete', dataset: 'orders' } }
    sessionStorage.setItem('facetivo.dashboard.draft:::test:panel:restored', JSON.stringify(draft))
    expect(dashboardDrafts.getPanel('', 'test', 'restored')).toEqual(draft)
    dashboardDrafts.clearPanel('', 'test', 'restored')
  })

  it('corrupt sessionStorage data does not enter the editor', () => {
    sessionStorage.setItem('facetivo.dashboard.draft:::broken', JSON.stringify({ name: 'Broken', description: '', body: { panels: [null] }, baseVersion: 1, revision: 1 }))
    expect(dashboardDrafts.get('', 'broken')).toBeNull()
  })
})
