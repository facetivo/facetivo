import { fireEvent, render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'
import type { DatasetColumnShape, DatasetShape } from '@console/types'
import { DatasetSQLFields } from './DatasetSQLFields'

const column = (name: string, roles: Partial<DatasetColumnShape>): DatasetColumnShape => ({
  name, type: 'text', show: false, filter: false, aggregate: false, join: false, time: false, ...roles,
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
  const roles = 'dimension · Filterable · aggregatable · temporal · Calculated columns'
  expect(row?.textContent).toBe(label)
  expect(field).toHaveAttribute('aria-expanded', 'false')
  expect(screen.queryByText(roles)).toBeNull()

  fireEvent.click(screen.getByRole('button', { name: 'Field type · All fields' }))
  fireEvent.click(screen.getByRole('menuitemradio', { name: 'Filterable' }))
  expect(screen.getByRole('button', { name: 'Field type · Filterable' })).toBeVisible()
  expect(screen.queryByRole('button', { name: 'region' })).toBeNull()

  fireEvent.click(screen.getByRole('button', { name: 'Field type · Filterable' }))
  fireEvent.click(screen.getByRole('menuitemradio', { name: 'dimension' }))
  expect(field).toBeVisible()
  expect(screen.getByRole('button', { name: 'region' })).toBeVisible()

  fireEvent.click(field)
  expect(screen.getByText(name, { exact: true })).toBeVisible()
  expect(screen.getByText(roles)).toBeVisible()
  expect(screen.getByText('paid_at', { exact: true })).toBeVisible()
  fireEvent.click(screen.getByRole('button', { name: `Insert ${name}` }))
  expect(insertName).toHaveBeenCalledWith(name)

  fireEvent.click(field)
  expect(row?.textContent).toBe(label)
})
