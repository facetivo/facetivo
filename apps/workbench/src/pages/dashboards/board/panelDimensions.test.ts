import { expect, it } from 'vitest'
import type { DashboardPanel, DatasetColumnShape } from '@console/types'
import { fieldExpression } from '../../../chart-spec/model/field'
import { buildQuestion, emptyForm, figure } from '../model/dashboard'
import { panelDimensions } from './panelDimensions'

it('uses the result aliases and localized headers of the panel’s grouping dimensions', () => {
  const form = { ...emptyForm('orders'), kind: 'bar' as const, rows: ['region'], columns: ['channel'], measures: ['sum:orders'] }
  const question = buildQuestion(form)
  expect(question.group).toEqual([1, 2])
  expect(panelDimensions({ question, viz: figure(form) }, {
    columns: ['channel', 'sum_orders', 'region'], headers: ['渠道', '订单量', '地区'],
    rows: [['Direct', 5, 'East'], ['Direct', 17, 'West'], ['Partner', 4, 'West']],
  })).toEqual([
    { key: 'region', label: '地区', values: ['East', 'West'] },
    { key: 'channel', label: '渠道', values: ['Direct', 'Partner'] },
  ])
})

it('allows derived grouping outputs and preserves null, empty strings, false, and typed numeric keys', () => {
  const select = [
    { key: 'month', expr: { kind: 'column' as const, name: 'day', grain: 'month' } },
    { key: 'value', expr: fieldExpression('orders[].channel') },
  ]
  const rows = [['2026-09', false], ['2026-09', 0], ['2026-10', '0'], ['2026-10', null], ['2026-10', ''], ['2026-10', {}]]
  const data = { columns: ['month', 'value'], headers: ['Month', 'Channel'], rows }
  expect(panelDimensions({ viz: { kind: 'table' }, question: { select, groupSets: [[select[0].expr], [select[1].expr]] } }, data))
    .toEqual([{ key: 'month', label: 'Month', values: ['2026-09', '2026-10'] },
      { key: 'value', label: 'Channel', values: [false, 0, '0', null, ''] }])
  expect(panelDimensions({ viz: { kind: 'table' }, question: { select, group: [1] } }, { ...data, columns: ['value'] })).toEqual([])
})

it('only exposes declared scalar dimensions when the panel is a detail table', () => {
  const column = (name: string, type: string, show: boolean): DatasetColumnShape => ({ name, type, show, filter: false, aggregate: false, time: false })
  const panel: Pick<DashboardPanel, 'question' | 'viz'> = {
    viz: { kind: 'table' }, question: { select: [
      { key: 'region', expr: fieldExpression('delivery.region') },
      { key: 'metric', expr: fieldExpression('metric') },
      { key: 'payload', expr: fieldExpression('payload') },
    ] },
  }
  const shape = { name: 'Orders', slug: 'orders', defaultLocale: 'en', measures: [], columns: [
    { ...column('delivery', 'struct', false), fields: [column('region', 'text', true)] },
    column('metric', 'number', false), column('payload', 'struct', true),
  ] }
  const data = { columns: ['region', 'metric', 'payload'], headers: ['Region', 'Metric', 'Payload'], rows: [['West', 101, {}]], shape }
  expect(panelDimensions(panel, data)).toEqual([{ key: 'region', label: 'Region', values: ['West'] }])
  expect(panelDimensions({ ...panel, viz: { kind: 'line' } }, data)).toEqual([])
})
