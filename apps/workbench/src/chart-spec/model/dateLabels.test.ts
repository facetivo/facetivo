import { expect, it } from 'vitest'
import { calendarGrain } from './field'
import { categoryLabels } from './format'

it('uses the chart grain for axes and the actual calendar date for table cells', () => {
  const start = '2026-07-01T00:00:00+08:00'
  const grain = calendarGrain({ kind: 'column', name: 'ordered', grain: 'month' })
  expect(categoryLabels([start], 'month')(start)).toBe('2026-07')
  expect(categoryLabels([start], grain)(start)).toBe('2026-07-01')
  expect(categoryLabels([start], 'hour')(start)).toBe('2026-07-01 00:00')
})

it('keeps distinct timestamps distinguishable if shortening would merge them', () => {
  const stamps = ['2026-07-01T00:00:01Z', '2026-07-01T00:00:45Z']
  expect(stamps.map(categoryLabels(stamps, 'minute'))).toEqual(stamps)
})
