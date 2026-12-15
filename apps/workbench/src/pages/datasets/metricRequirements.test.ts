import { expect, it } from 'vitest'
import { metricErrorOffset } from '@console/components/dataset/fields/metricError'
import type { DatasetDefinitionMetadata, SQLRunError } from '@console/types'
import { metricRequirements } from './metricRequirements'

it('checks every referenced metric against named conditions without adding filters', () => {
  const metric: DatasetDefinitionMetadata = { name: 'paid', kind: 'metric', description: '', expression: 'sum(amount)',
    requires: { mode: 'all', conditions: ['valid', 'paid_only'] } }
  const another: DatasetDefinitionMetadata = { ...metric, name: 'sales',
    requires: { mode: 'any', conditions: ['paid_only', 'settled'] } }
  const applied = ['paid_only']
  const required = metricRequirements([metric, another], ['paid', 'sales'], applied)
  expect(required).toEqual([{ metric, mode: 'all', missing: ['valid'] }])
  expect(metricRequirements([metric, another], ['sales'], ['valid'])[0].missing).toEqual(['paid_only', 'settled'])
  expect(applied).toEqual(['paid_only'])
})

it('locates a missing reference after multibyte text in a multiline SQL editor', () => {
  const sql = 'SELECT\n  "额💵", @paid_revenue FROM sales'
  const error: SQLRunError = { code: 'metric_constraint_unsatisfied', message: '', details: { violations: [
    { metric: 'paid_revenue', dataset: 'sales', conditions: ['paid'], mode: 'all', reason: 'missing', line: 2, column: 9 },
  ] } }
  expect(metricErrorOffset(error, sql)).toBe(sql.indexOf('@'))
})
