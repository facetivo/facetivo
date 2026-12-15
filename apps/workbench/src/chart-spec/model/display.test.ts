// The display layer's arithmetic, checked without a page: formats, rules, totals, bins, changes,
// and the form that writes a panel. Every function here is pure, so each case is a value in and a
// value out.

import { it } from 'vitest'
import type { DashboardPanel, PanelCompareAnswer } from '@console/types'
import { axisText, change, figure, formatFor, pointsText } from './format'
import { contrast, lookColumn, meets, readable } from './conditional'
import { columnSums, numericColumns, shareOf, totalsOf } from './totals'
import { changeOf, changesAt, compareRequest, pointsScale, toneOf } from './compare'
import { binsOf } from '../render/option'
import {
  addressWithDefaults,
  defaultsOf,
  answerKeys,
  buildQuestion,
  displayFor,
  emptyForm,
  figure as drawingOf,
  formReady,
  groupConditions,
  readPanelForm,
} from '../../pages/dashboards/model/dashboard'

const check = (condition: unknown, label: string) => {
  if (!condition) throw new Error(label)
}

export function runDisplayTests(): number {
  let count = 0
  const test = (name: string, body: () => void) => {
    try {
      body()
      count += 1
    } catch (error) {
      throw new Error(`${name}: ${error instanceof Error ? error.message : String(error)}`)
    }
  }

  test('a column format overrides the panel and keeps what it does not say', () => {
    const panel = {
      format: { unit: 'currency' as const, currency: 'USD', decimals: 0 },
      viz: { fields: { margin: { unit: 'percent' as const, decimals: 1, percentScale: 'ratio' as const } } },
    }
    check(formatFor('spend', panel)?.unit === 'currency', 'a column with no format fell off the panel format')
    const margin = formatFor('margin', panel)
    check(margin?.unit === 'percent' && margin.currency === 'USD', `merged as ${JSON.stringify(margin)}`)
  })

  test('a percentage is multiplied only when the column says it is a ratio', () => {
    check(figure(0.25, { unit: 'percent', decimals: 1, percentScale: 'ratio' }, 'en') === '25%', 'ratio')
    check(figure(0.25, { unit: 'percent', decimals: 2 }, 'en') === '0.25%', 'value kept its old meaning')
  })

  test('prefix and suffix sit around the number, inside the currency sign', () => {
    const written = figure(12, { unit: 'currency', currency: 'USD', decimals: 0, prefix: '~', suffix: ' net' }, 'en')
    check(written === '$~12 net', `written as ${written}`)
    check(figure(3, { suffix: ' pcs', decimals: 0 }, 'en') === '3 pcs', 'plain suffix')
  })

  test('a change is written as its magnitude with one decimal', () => {
    check(change(0.0823, 'en') === '8.2%', 'positive')
    check(change(-0.014, 'en') === '1.4%', 'the sign belongs to the arrow, not the text')
  })

  test('a data bar is measured against the largest magnitude, and zeros draw nothing', () => {
    const looks = lookColumn([10, '5', null, -20], { field: 'x', mode: 'bar' })
    check(looks[0].bar === 0.5 && looks[1].bar === 0.25, `bars ${JSON.stringify(looks)}`)
    check(looks[2].bar === undefined, 'a blank drew a bar')
    check(looks[3].bar === 1 && looks[3].negative, 'a negative bar')
    const zeros = lookColumn([0, 0], { field: 'x', mode: 'bar' })
    check(zeros.every((one) => one.bar === undefined), 'a column of zeros drew bars')
  })

  test('a scale runs low to high, honours fixed ends and centres one value', () => {
    const looks = lookColumn([1, 2, 3], { field: 'x', mode: 'scale' })
    check(looks[0].scale === 0 && looks[1].scale === 0.5 && looks[2].scale === 1, 'auto ends')
    const fixed = lookColumn([5], { field: 'x', mode: 'scale', min: '0', max: '10' })
    check(fixed[0].scale === 0.5, 'fixed ends')
    const flat = lookColumn([4, 4], { field: 'x', mode: 'scale' })
    check(flat.every((one) => one.scale === 0.5), 'one value is the middle')
  })

  test('the first icon rule a value meets decides its icon', () => {
    const rules = {
      field: 'x',
      mode: 'icons' as const,
      rules: [
        { op: 'gt' as const, value: '0', icon: 'up' as const },
        { op: 'gte' as const, value: '0', icon: 'flat' as const },
      ],
    }
    const looks = lookColumn([1, 0, -1, null], rules)
    check(looks[0].icon === 'up' && looks[0].tone === 'success', 'first match and its tone')
    check(looks[1].icon === 'flat', 'second rule')
    check(looks[2].icon === undefined && looks[3].icon === undefined, 'no match takes no room')
    check(meets('east', 'eq', 'east') && !meets('east', 'gt', 'a'), 'text compares by equality only')
  })

  test('an author colour is used only where it can be seen on both pages', () => {
    check(readable('#2563eb') === '#2563eb', 'a mid blue is readable on both')
    check(readable('#fefefe') === undefined, 'near white is not readable on the light page')
    check(readable('#111111') === undefined, 'near black is not readable on the dark page')
    check(contrast('#000000', '#ffffff') > 20, 'contrast of black on white')
  })

  test('boolean dimensions never contribute a 1 or 0 to numeric totals and shares', () => {
    const rows = [[true, '12'], [false, 18]]
    check(numericColumns(rows, 2).join() === 'false,true', 'boolean as category')
    const looks = lookColumn([true, false], { field: 'paid', mode: 'sign', plus: true })
    check(!looks[0].plus && !meets(true, 'eq', '1'), 'boolean as a positive number')
    check(meets(false, 'eq', 'false'), 'boolean equality')
    check(columnSums(rows, 2)[0] === null && shareOf(true, 10) === null, 'boolean share')
    check(totalsOf(rows, 2, { fn: 'sum' }, false)?.values[0] === null, 'boolean sum')
  })

  test('totals sum numeric columns and refuse a truncated answer', () => {
    const rows = [
      ['east', '10', 2],
      ['west', '30', null],
    ]
    check(numericColumns(rows, 3).join() === 'false,true,true', 'numeric columns')
    const sum = totalsOf(rows, 3, { fn: 'sum' }, false)
    check(sum?.values[1] === 40 && sum.values[2] === 2 && sum.values[0] === null, 'sum')
    const avg = totalsOf(rows, 3, { fn: 'avg' }, false)
    check(avg?.values[1] === 20 && avg.values[2] === 2, 'avg skips blanks')
    const count = totalsOf(rows, 3, { fn: 'count' }, false)
    check(count?.values[2] === 1, 'count counts values, not rows')
    check(totalsOf(rows, 3, { fn: 'sum' }, true) === null, 'a truncated answer has no total')
    const sums = columnSums(rows, 3)
    check(shareOf('10', sums[1]) === 0.25 && shareOf(null, sums[1]) === null, 'share of total')
  })

  test('bins cover the range and every value lands in one', () => {
    const bins = binsOf([0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10], 5)
    check(bins.length === 5, 'bin count')
    check(bins.reduce((total, one) => total + one.count, 0) === 11, 'every value counted once')
    check(bins[4].to === 10 && bins[4].count === 3, 'the last bin includes the largest value')
    check(binsOf([3, 3, 3], 10).length === 1, 'one value is one bin')
    check(binsOf([], 10).length === 0, 'no values, no bins')
  })

  test('a change is relative to the earlier value and nothing against zero', () => {
    check(changeOf(110, 100) === 0.1, 'rise')
    check(changeOf('90', '100') === -0.1, 'fall, from text')
    check(changeOf(5, 0) === null && changeOf(5, null) === null, 'no base')
    check(toneOf(0.1, 'up') === 'good' && toneOf(0.1, 'down') === 'bad', 'good direction')
    check(toneOf(-0.1, 'down') === 'good' && toneOf(0.1, 'neutral') === 'neutral', 'falling cost is good')
  })

  test('a comparison reads the earlier row lined up with each current row', () => {
    const answer: PanelCompareAnswer = {
      current: { columns: ['region', 'spend'], rows: [['east', 120], ['west', 80]], rowCount: 2, truncated: false, elapsedMs: 1 },
      previous: { yoy: [['east', 100], null], previous: [['east', 150], ['west', 80]] },
    }
    const compare = { timeField: 'd', kinds: ['yoy', 'previous'] as ('yoy' | 'previous')[], metrics: [{ key: 'spend', good: 'up' as const }] }
    const east = changesAt(answer, compare, 0, 1)
    check(east[0].ratio === 0.2 && east[0].direction === 'up' && east[0].tone === 'good', 'east year on year')
    check(east[1].ratio === -0.2 && east[1].tone === 'bad', 'east period on period')
    const west = changesAt(answer, compare, 1, 1)
    check(west[0].ratio === null && west[1].direction === 'flat', 'west: no year, flat period')
  })

  test('a rate compares in percentage points', () => {
    const answer: PanelCompareAnswer = {
      current: { columns: ['margin'], rows: [[0.22]], rowCount: 1, truncated: false, elapsedMs: 1 },
      previous: { previous: [[0.2]] },
    }
    const compare = { timeField: 'd', kinds: ['previous'] as ('yoy' | 'previous')[], metrics: [{ key: 'margin', good: 'up' as const }] }
    const scale = pointsScale({ unit: 'percent', percentScale: 'ratio' })
    check(scale === 100 && pointsScale({ unit: 'percent' }) === 1 && pointsScale({ unit: 'currency' }) === null, 'scale')
    const [one] = changesAt(answer, compare, 0, 0, scale)
    check(Math.abs((one.points ?? 0) - 2) < 1e-9 && one.ratio === null && one.tone === 'good', `points ${JSON.stringify(one)}`)
    check(pointsText(-2, 'en') === '2.0pp', 'written in points')
  })

  test('an axis is written in its numbers\' unit', () => {
    check(axisText(0.2, { unit: 'percent', percentScale: 'ratio', decimals: 1 }, 'en') === '20%', 'rate axis')
    check(axisText(12000, { unit: 'currency', currency: 'USD' }, 'en') === '$12k', 'money axis')
    check(axisText(12000, undefined, 'en') === '12k', 'plain axis')
  })

  test('a dataset panel compares on its grouped keys and its time bucket', () => {
    const request = compareRequest({
      question: {
        select: [
          { expr: { kind: 'column', name: 'ordered_at', grain: 'week' }, key: 'ordered_at_week' },
          { expr: { kind: 'column', name: 'region' }, key: 'region' },
          { expr: { kind: 'call', fn: 'sum' }, key: 'sum_amount' },
        ],
        group: [1, 2],
      },
      viz: { compare: { timeField: 'ordered_at', kinds: ['previous'], metrics: [{ key: 'sum_amount', good: 'up' }] } },
    })
    check(request.timeKey === 'ordered_at_week' && request.grain === 'week', `time ${JSON.stringify(request)}`)
    check(request.keys?.join() === 'region', 'keys')
    const statement = compareRequest({
      sql: 'select 1',
      viz: { compare: { timeField: 'period', grain: 'month', kinds: ['yoy'], metrics: [] } },
    })
    check(statement.timeKey === 'period' && statement.grain === 'month' && statement.keys === undefined, 'statement')
  })

  test('a form keeps everything a panel carries through a round trip', () => {
    const panel: DashboardPanel = {
      id: 'p1',
      x: 0,
      y: 0,
      w: 6,
      h: 7,
      dataset: 'orders',
      question: {
        select: [
          { expr: { kind: 'column', name: 'region' }, key: 'region' },
          { expr: { kind: 'call', fn: 'sum', args: [{ kind: 'column', name: 'amount' }] }, key: 'sum_amount' },
        ],
        group: [1],
        order: [{ expr: { kind: 'call', fn: 'sum', args: [{ kind: 'column', name: 'amount' }] }, desc: true }],
        limit: 10,
      },
      viz: {
        kind: 'table',
        style: { zebra: true, density: 'compact' },
        fields: { sum_amount: { unit: 'currency', currency: 'CNY' } },
        conditional: [{ field: 'sum_amount', mode: 'bar' }],
        totals: { fn: 'sum' },
      },
      title: { zh: '区域销售额', en: 'Sales by region' },
      labels: { sum_amount: { zh: '销售额', en: 'Sales' } },
    }
    const form = readPanelForm(panel)
    check(form.order?.by === 'sum:amount' && form.order.desc, `order ${JSON.stringify(form.order)}`)
    check(form.limit === 10, 'limit')
    check(form.labels?.sum_amount !== undefined, 'labels')
    check(typeof form.title === 'object', 'a title per language was kept')
    const drawn = drawingOf(form)
    check(drawn.style?.zebra && drawn.fields?.sum_amount && drawn.conditional?.length === 1 && drawn.totals, 'display')
    const asked = buildQuestion(form) as { order: { desc: boolean }[]; limit: number }
    check(asked.order[0].desc && asked.limit === 10, 'top N survives')
    check(answerKeys(form).join() === 'region,sum_amount', 'answer keys')
  })

  test('a kind keeps only the settings it can draw', () => {
    const display = {
      style: { zebra: true },
      reference: [{ kind: 'avg' as const }],
      totals: { fn: 'sum' as const },
      bins: 12,
      compare: { timeField: 'd', kinds: ['previous' as const], metrics: [{ key: 'x', good: 'up' as const }] },
    }
    const pie = displayFor('pie', display)
    check(!pie.style && !pie.reference && !pie.totals && !pie.bins && !pie.compare, 'a pie carried a table')
    const line = displayFor('line', display)
    check(line.reference && line.compare && !line.style, 'a line keeps lines and comparisons')
    check(displayFor('histogram', display).bins === 12, 'a histogram keeps its bins')
  })

  test('a new table starts striped and a histogram asks for raw values', () => {
    check(emptyForm('orders').display.style?.zebra === true, 'new panels are striped')
    const form = { ...emptyForm('orders'), kind: 'histogram' as const, measures: ['sum:amount'] }
    const asked = buildQuestion(form) as { select: { expr: { kind: string } }[]; group?: unknown }
    check(asked.select[0].expr.kind === 'column' && asked.group === undefined, 'raw values, no grouping')
    check(formReady(form), 'a histogram with a column is ready')
    check(!formReady({ ...form, measures: [''] }), 'without one it is not')
  })

  test('a board opened without values writes its defaults into the address', () => {
    const filters = [
      { id: 'date1', slot: { field: 'd' }, kind: 'date' as const, default: 'last7d' },
      { id: 'reg1', slot: { field: 'region' }, kind: 'enum' as const, default: ['east'] },
    ]
    const now = new Date(2026, 10, 14, 10)
    const next = addressWithDefaults(new URLSearchParams('x=1'), filters, defaultsOf(filters, now))
    check(next?.get('f.date1') === '2026-11-08..2026-11-14', `date ${next?.get('f.date1')}`)
    check(next?.get('f.reg1') === 'east' && next.get('x') === '1', 'enum and foreign keys')
    check(addressWithDefaults(next!, filters, defaultsOf(filters, now)) === null, 'an address that says everything is left alone')
  })

  test('a date filter narrows a panel by both ends', () => {
    const conditions = groupConditions(
      [{ id: 'date1', slot: { field: 'd' }, kind: 'date' }],
      { date1: ['2026-11-07', '2026-11-14'] },
    )
    check(conditions.length === 2 && conditions[0].op === 'gte' && conditions[1].op === 'lt', 'half-open span')
    check(conditions[1].values[0] === '2026-11-15', `the last day picked is included: ${conditions[1].values[0]}`)
  })

  test('a figure reopened keeps the number it asks for', () => {
    const panel: DashboardPanel = {
      id: 'kpi',
      x: 0,
      y: 0,
      w: 3,
      h: 4,
      dataset: 'orders',
      question: {
        select: [{ key: 'sum_amount', expr: { kind: 'call', fn: 'sum', args: [{ kind: 'column', name: 'amount' }] } }],
      },
      viz: { kind: 'number' },
    }
    const form = readPanelForm(panel)
    const asked = buildQuestion(form) as { select: { key: string }[] }
    check(asked.select.length === 1 && asked.select[0].key === 'sum_amount', `select ${JSON.stringify(asked.select)}`)
    check(formReady(form), 'a figure with a number is ready')
  })

  test('a bucketed axis is not read back as a number', () => {
    const panel: DashboardPanel = {
      id: 'daily',
      x: 0,
      y: 0,
      w: 6,
      h: 6,
      dataset: 'orders',
      question: {
        group: [1],
        select: [
          { key: 'ordered_at_day', expr: { kind: 'column', name: 'ordered_at', grain: 'day' } },
          { key: 'sum_amount', expr: { kind: 'call', fn: 'sum', args: [{ kind: 'column', name: 'amount' }] } },
        ],
      },
      viz: { kind: 'bar', x: 'ordered_at_day', y: 'sum_amount' },
    }
    const form = readPanelForm(panel)
    check(form.rows[0] === 'ordered_at@day', `rows ${JSON.stringify(form.rows)}`)
    check(form.measures.length === 1 && form.measures[0] === 'sum:amount', `measures ${JSON.stringify(form.measures)}`)
  })

  test('a column writes zero, plus and parentheses the way it was told', () => {
    check(figure(0, { zero: 'dash' }) === '—', 'a zero as a dash')
    check(figure(0, { zero: 'blank' }) === '', 'a zero as blank')
    check(figure(1234, { sign: 'plus' }, 'en') === '+1,234', `a plus ${figure(1234, { sign: 'plus' }, 'en')}`)
    check(figure(-1234, { negative: 'parentheses' }, 'en') === '(1,234)', 'accounting parentheses')
    check(figure(-1234, { negative: 'minus' }, 'en') === '-1,234', 'the ordinary minus')
    check(figure(1234, { unit: 'currency', currency: 'USD', sign: 'plus' }, 'en').startsWith('+$'), 'a plus leads the unit')
  })

  test('a sign rule colours a value by which side of zero it is on', () => {
    const rule = { field: 'delta', mode: 'sign' as const, positiveTone: 'success' as const, negativeTone: 'danger' as const, plus: true }
    const looks = lookColumn([2, -2, 0, null], rule)
    check(looks[0].plus === true && looks[0].ink?.includes('success'), `positive ${JSON.stringify(looks[0])}`)
    check(looks[1].ink?.includes('danger') && !looks[1].plus, 'negative')
    check(!looks[2].ink && !looks[2].plus, 'zero is neither side')
    check(!looks[3].ink && !looks[3].plus, 'a blank is neither side')
  })

  test('a column keeps its own alignment, and a bar keeps its value labels', () => {
    const form = emptyForm('orders')
    form.kind = 'bar'
    form.rows = ['region']
    form.measures = ['sum:amount']
    form.display = {
      fields: { sum_amount: { align: 'center' } },
      showValues: true,
      header: { fill: '#e0e7ff' },
    }
    const viz = drawingOf(form)
    check(viz.showValues === true, 'the labels are saved')
    check(viz.header?.fill === '#e0e7ff', 'the title fill is saved')
    check(viz.fields?.sum_amount?.align === 'center', 'the column alignment is saved')
    check(formatFor('sum_amount', { viz })?.align === 'center', 'and read back')
    check(formatFor('other', { viz }) === undefined, 'an unconfigured column inherits nothing of its own')
  })

  return count
}

it('runs the display layer cases', () => { runDisplayTests() })
