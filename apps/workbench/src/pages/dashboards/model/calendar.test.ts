import { expect, it } from 'vitest'
import type { DashboardFilter, DashboardPanel } from '@console/types'
import { ROW_COUNT } from '../../../chart-spec/model/field'
import { dateValues, resolveRange, weekdays } from './calendar'
import { buildQuestion, defaultsOf, emptyForm, groupCalendars, groupConditions, readFilters, writeFilters } from './dashboard'

const date: DashboardFilter = { id: 'orders', kind: 'date', slot: { field: 'ordered' }, default: 'wtd' }
const group = { id: 'sales', dataset: 'orders', title: 'Sales', filters: [date] }

function weekly(id: string, field: string, start: string, section = group.id): DashboardPanel {
  const form = { ...emptyForm('orders'), rows: [field + '@week'], measures: [ROW_COUNT], weekStarts: { [field]: start } }
  return { id, section, question: buildQuestion(form), x: 0, y: 0, w: 6, h: 6, viz: { kind: 'bar' } }
}

it('uses the weekly bucket for this field and group while filtering days independently', () => {
  const panels = [weekly('sales', 'ordered', '6'), weekly('other', 'shipped', '4'), weekly('peer', 'ordered', '7', 'returns')]
  const now = new Date(2026, 11, 15, 10)
  const starts = groupCalendars([group], panels)
  expect(starts.get(date.id)).toBe('6')
  const filters = [{ ...date, weekdays: [...weekdays] }]
  const values = defaultsOf(filters, now, starts)
  expect(values.orders).toEqual(['2026-12-12', '2026-12-15', ...weekdays])
  const fromLink = readFilters(writeFilters(values, filters), filters)
  expect(fromLink).toEqual(values)
  expect(groupConditions(filters, fromLink)).toEqual([
    { field: 'ordered', op: 'gte', values: ['2026-12-12'] },
    { field: 'ordered', op: 'lt', values: ['2026-12-16'] },
    { field: 'ordered', op: 'weekday', values: weekdays },
  ])
  const conflict = groupCalendars([group], [...panels, weekly('all', 'ordered', '7')])
  expect(defaultsOf([date], now, conflict).orders).toEqual(['2026-12-14', '2026-12-15'])
})

it('keeps completed calendar periods distinct from rolling windows across boundaries', () => {
  const now = new Date(2024, 2, 2, 11, 30)
  expect(resolveRange('previousWeek', now, '6')).toEqual(['2024-02-24', '2024-03-01'])
  expect(resolveRange('previousWeek', now)).toEqual(['2024-02-19', '2024-02-25'])
  expect(resolveRange('last1w', now)).toEqual(['2024-02-25', '2024-03-02'])
  expect(resolveRange('previousMonth', now)).toEqual(['2024-02-01', '2024-02-29'])
  expect(resolveRange('previousQuarter', now)).toEqual(['2023-10-01', '2023-12-31'])
  expect(resolveRange('qtd', now)).toEqual(['2024-01-01', '2024-03-02'])
  expect(resolveRange('previousYear', now)).toEqual(['2023-01-01', '2023-12-31'])
  expect(resolveRange('previousQuarter', new Date(2026, 9, 1))).toEqual(['2026-07-01', '2026-09-30'])
})

it('preserves a weekday-only selection and an explicit reset in a shared link', () => {
  const values = { orders: dateValues(null, ['7', '6']) }
  expect(groupConditions([date], readFilters(writeFilters(values, [date]), [date]))).toEqual([
    { field: 'ordered', op: 'weekday', values: ['6', '7'] },
  ])
  expect(readFilters(writeFilters({ orders: [] }, [date]), [date])).toEqual({ orders: [] })
  expect(dateValues(null, ['6', '6'])).toEqual([])
  expect(dateValues(null, [...weekdays, '6', '7'])).toEqual([])
})

it('keeps time bounds precise and calendar days inclusive across month and year boundaries', () => {
  const now = new Date(2024, 2, 1, 1, 15, 30)
  expect(resolveRange('last2h', now)).toEqual(['2024-02-29T23:15:30', '2024-03-01T01:15:30'])
  expect(resolveRange('last7d', now)).toEqual(['2024-02-24', '2024-03-01'])
  expect(resolveRange('last2w', now)).toEqual(['2024-02-17', '2024-03-01'])
  expect(resolveRange('last1q', now)).toEqual(['2023-12-02', '2024-03-01'])
  expect(resolveRange('last1m', new Date(2024, 2, 30))).toEqual(['2024-02-29', '2024-03-30'])
  expect(resolveRange('last0w', now)).toBeNull()
  expect(resolveRange('last101y', now)).toBeNull()
  expect(groupConditions([date], { orders: ['09:00', '17:30'] })[1]).toEqual({ field: 'ordered', op: 'lte', values: ['17:30'] })
})
