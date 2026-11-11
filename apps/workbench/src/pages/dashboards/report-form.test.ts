import type { DashboardPanel } from '@console/types'
import type { PanelReport } from '@console/lib/report'
import { buildQuestion, emptyForm, figure, readPanelForm } from './dashboard'

const equal = (actual: unknown, expected: unknown, name: string) => {
  if (JSON.stringify(actual) !== JSON.stringify(expected)) throw new Error(`${name}: ${JSON.stringify(actual)}`)
}
const report: PanelReport = { preset: 'generic', metrics: { cpi: { kind: 'cpi', numerator: 'sum_spend', denominator: 'sum_installs' } } }
const question = { select: [
  { key: 'day', expr: { kind: 'column', name: 'day' } },
  { key: 'sum_spend', expr: { kind: 'call', fn: 'sum', args: [{ kind: 'column', name: 'spend' }] } },
  { key: 'sum_installs', expr: { kind: 'call', fn: 'sum', args: [{ kind: 'column', name: 'installs' }] } },
], group: { levels: ['day'] } }
const panel: DashboardPanel = { id: 'test', x: 0, y: 0, w: 6, h: 4, dataset: 'ads', question, viz: { kind: 'line', x: 'day', y: 'cpi' }, report }
const reopened = readPanelForm(panel)
equal(figure({ ...reopened, title: 'New title' }), panel.viz, 'title edit preserves derived drawing')
equal(buildQuestion({ ...reopened, title: 'New title' }), question, 'title edit preserves source selection')
const fresh = { ...emptyForm('ads'), rows: ['day'], measures: ['sum:spend', 'sum:installs'], kind: 'line' as const, report }
equal(figure(fresh).y, 'cpi', 'new report draws derived metric not helper inputs')
const freshQuestion = buildQuestion(fresh) as { select: { key: string }[] }
equal(freshQuestion.select.map((one) => one.key), ['day', 'sum_spend', 'sum_installs'], 'query still selects helpers')
const changed = { ...reopened, report: { preset: 'generic' as const, metrics: { ...report.metrics, installs: { kind: 'install' as const, source: 'sum_installs' } } } }
equal(figure(changed).series?.map((one) => one.key), ['cpi', 'installs'], 'metric configuration changes drawing')
const declaredTable: DashboardPanel = { ...panel, viz: { kind: 'table' }, question: {
  select: [{ key: 'day', expr: { kind: 'column', name: 'day' } }, { key: 'spend', expr: { kind: 'column', name: 'spend' } }, { key: 'installs', expr: { kind: 'column', name: 'installs' } }], group: [1],
} }
const tableForm = readPanelForm(declaredTable)
equal(tableForm.rows, ['day'], 'table dimensions come from group positions')
equal(tableForm.measures, ['spend', 'installs'], 'declared measures do not become table dimensions')
equal(buildQuestion(tableForm), declaredTable.question, 'declared table query survives editing')
const bareTable = { ...emptyForm('ads'), kind: 'table' as const, rows: ['day'], measures: [''] }
equal(figure(bareTable), { kind: 'table', x: 'day' }, 'bare table has no invented measure')
const movingFilter = { field: 'day', op: 'last' as const, values: ['now-7d'] }
const filteredPanel = { ...declaredTable, filters: [movingFilter] }
equal(readPanelForm(filteredPanel).filters, [movingFilter], 'moving time window survives report edit')
console.log('Report derived-metric edit and new-panel regressions passed')
