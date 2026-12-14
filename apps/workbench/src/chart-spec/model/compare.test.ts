import { expect, it } from 'vitest'
import type { PanelCompare, PanelCompareAnswer } from '@console/types'
import { changesAt, changeText, compareRequest, offsetUnits, periodText } from './compare'

const answer: PanelCompareAnswer = {
  current: { columns: ['rate'], rows: [[0.25], [0.125]], rowCount: 2, elapsedMs: 1, truncated: false },
  previous: { previous: [[0.2], [0]] },
}
const compare: PanelCompare = {
  timeField: 'ordered', kinds: ['previous'], metrics: [{ key: 'rate', good: 'down' }], decimals: 2,
}

it('distinguishes percentage points, relative changes and absolute changes', () => {
  const [points] = changesAt(answer, compare, 0, 0, 100)
  expect(points).toMatchObject({ tone: 'bad', direction: 'up' })
  expect(changeText(points, 'en')).toBe('5.00pp')
  const [relative] = changesAt(answer, { ...compare, display: 'relative' }, 0, 0, 100)
  expect(changeText(relative, 'en')).toBe('25.00%')
  const [difference] = changesAt(answer, { ...compare, display: 'difference' }, 0, 0)
  expect(changeText(difference, 'en')).toBe('0.05')
})

it('retains zero as a valid baseline while leaving undefined growth blank', () => {
  const [growth] = changesAt(answer, compare, 1, 0)
  expect(changeText(growth, 'en')).toBeUndefined()
  const [prior] = changesAt(answer, { ...compare, display: 'baseline' }, 1, 0)
  expect(prior).toMatchObject({ tone: 'neutral', direction: null, baseline: 0 })
  expect(changeText(prior, 'en')).toBe('0')
})

it('sends offsets only for prior periods and keeps weekly buckets aligned', () => {
  const offset = { unit: 'week' as const, count: 4 }
  expect(offsetUnits('week')).toEqual(['week'])
  expect(compareRequest({ viz: { compare: { ...compare, offset } } })).toMatchObject({ offset })
  expect(compareRequest({ viz: { compare: { ...compare, offset, kinds: ['yoy'] } } })).not.toHaveProperty('offset')
})

it('shows inclusive calendar dates and respects timestamp endpoint precision', () => {
  expect(periodText({ from: '2028-02-01', to: '2028-03-01' })).toBe('2028-02-01 – 2028-02-29')
  expect(periodText({ from: '2028-02-28', fromExclusive: true, to: '2028-02-29', toInclusive: true })).toBe('2028-02-29')
  expect(periodText({ from: '08:30', to: '17:00', toInclusive: true })).toBe('[08:30, 17:00]')
})
