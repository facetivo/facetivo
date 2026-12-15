import { fireEvent, render, screen, within } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'
import type { DatasetColumnShape, DatasetShape } from '@console/types'
import { DatasetSQLFields } from './DatasetSQLFields'

const column = (name: string, roles: Partial<DatasetColumnShape>): DatasetColumnShape => ({
  name, type: 'text', show: false, filter: false, aggregate: false, time: false, ...roles,
})

it('keeps fields with multiple roles discoverable and inserts their full SQL name', () => {
  localStorage.setItem('facetivo.locale', 'en')
  const name = 'first_fulfilled_order_across_all_business_channels'
  const label = 'First fulfilled order across all business channels'
  const dataset: DatasetShape = {
    slug: 'orders', name: 'Orders', defaultLocale: 'en',
    columns: [
      column(name, { show: true, filter: true, aggregate: true, time: true, expression: 'paid_at', labels: { en: label } }),
      column('region', { show: true }),
    ],
    measures: [],
  }
  const insertName = vi.fn()
  render(<I18nProvider><DatasetSQLFields dataset={dataset} insertName={insertName} /></I18nProvider>)

  const field = screen.getByRole('button', { name: label })
  const row = field.closest('li')
  const actions = ['Group rows', 'Filter data', 'Count or count distinct', 'Analyze by time']
  expect(row?.textContent).toBe(label + 'Text')
  expect(field).toHaveAttribute('aria-haspopup', 'dialog')
  expect(screen.queryByRole('dialog')).toBeNull()

  fireEvent.click(screen.getByRole('button', { name: 'Field type · All fields' }))
  fireEvent.click(screen.getByRole('menuitemradio', { name: 'Filterable' }))
  expect(screen.getByRole('button', { name: 'Field type · Filterable' })).toBeVisible()
  expect(screen.queryByRole('button', { name: 'region' })).toBeNull()

  fireEvent.click(screen.getByRole('button', { name: 'Field type · Filterable' }))
  fireEvent.click(screen.getByRole('menuitemradio', { name: 'Dimension' }))
  expect(field).toBeVisible()
  expect(screen.getByRole('button', { name: 'region' })).toBeVisible()

  fireEvent.click(field)
  expect(screen.getByText('"' + name + '"', { exact: true })).toBeVisible()
  expect(within(screen.getByRole('dialog')).getAllByRole('listitem').map((item) => item.textContent)).toEqual(actions)
  expect(screen.getByText('paid_at', { exact: true })).toBeVisible()
  fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: `Insert ${name}` }))
  expect(insertName).toHaveBeenCalledWith(name)
  expect(row?.textContent).toBe(label + 'Text')
})

it('finds and inserts named children while keeping anonymous collection paths out of SQL', () => {
  localStorage.setItem('facetivo.locale', 'zh')
  const longName = 'customer_reconciliation_partition_reference'
  const dataset: DatasetShape = {
    slug: 'orders', name: '订单', defaultLocale: 'en', measures: [],
    columns: [
      column('profile', { type: 'struct', fields: [
        column(longName, { type: 'number', nativeType: 'BIGINT', filter: true, time: true,
          labels: { en: 'Partition reference', zh: '分区时间' },
          descriptions: { en: 'Time reference', zh: '毫秒分区时间' }, format: { kind: 'epoch', unit: 'ms' } }),
      ] }),
      column('items', { type: 'array', element: column('', { type: 'text' }) }),
    ],
  }
  const insertName = vi.fn()
  render(<I18nProvider><DatasetSQLFields dataset={dataset} insertName={insertName} /></I18nProvider>)
  fireEvent.click(screen.getByRole('button', { name: 'items 的子字段' }))
  const element = screen.getByRole('button', { name: '元素' })
  expect(within(element.closest('li')!).queryByRole('button', { name: /插入/ })).toBeNull()

  fireEvent.change(screen.getByRole('textbox'), { target: { value: '分区时间' } })
  fireEvent.click(screen.getByRole('button', { name: '分区时间' }))
  const detail = within(screen.getByRole('dialog', { name: '字段属性' }))
  expect(detail.getByText('毫秒分区时间')).toBeVisible()
  expect(detail.getAllByRole('listitem').map((item) => item.textContent)).toEqual(['筛选数据', '按时间分析'])
  expect(detail.getByText('BIGINT')).toBeVisible()
  expect(detail.getByText('ms')).toBeVisible()
  fireEvent.click(detail.getByRole('button', { name: /插入/ }))
  expect(insertName).toHaveBeenCalledWith(`"profile"."${longName}"`, true)
})

it('finds a definition by its localized label and inserts its unversioned SQL reference from the row and the drawer', () => {
  localStorage.setItem('facetivo.locale', 'zh')
  const legacy = { name: 'net_revenue', labels: { en: 'Net revenue', zh: '净收入' },
    kind: 'metric' as const, version: 2, description: '', expression: 'SUM(amount)',
    requires: { mode: 'all' as const, conditions: ['paid_only'] } }
  const dataset: DatasetShape = {
    slug: 'orders', name: '订单', defaultLocale: 'en', columns: [], measures: [],
    dataDefinitions: [legacy, { name: 'paid_only', kind: 'filter', description: '', expression: 'paid = true', labels: { zh: '已支付' } }],
  }
  const insertName = vi.fn()
  render(<I18nProvider><DatasetSQLFields dataset={dataset} insertName={insertName} /></I18nProvider>)
  fireEvent.change(screen.getByRole('textbox'), { target: { value: '净收入' } })
  fireEvent.click(screen.getByRole('button', { name: /插入.*@net_revenue/ }))
  fireEvent.click(screen.getByRole('button', { name: '净收入' }))
  const detail = within(screen.getByRole('dialog', { name: '字段属性' }))
  expect(detail.getByText('@net_revenue')).toBeVisible()
  expect(detail.getByText('已支付 (@paid_only)')).toBeVisible()
  expect(detail.queryByText(/#2/)).toBeNull()
  fireEvent.click(detail.getByRole('button', { name: /插入.*@net_revenue/ }))
  expect(insertName.mock.calls).toEqual([['@net_revenue', true], ['@net_revenue', true]])
})
