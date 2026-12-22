import '@testing-library/jest-dom/vitest'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'
import { adminApi as api } from '@console/lib/api'
import { DatasetDomainDialog } from './DatasetDomainDialog'

vi.mock('@console/state/auth', () => ({ useAuth: () => ({ can: () => true }) }))

it('keeps the draft and returns focus on cancellation of a domain deletion', async () => {
  localStorage.setItem('facetivo.locale', 'en')
  const user = userEvent.setup()
  const close = vi.fn()
  const saved = vi.fn()
  const remove = vi.spyOn(api, 'deleteDatasetDomain').mockRejectedValue(new Error('Already in use'))
  render(<I18nProvider>
    <DatasetDomainDialog domain={{ id: 'domain', name: 'Sales', kind: 'single', version: 2, description: '', datasetCount: 0 }}
      sources={[]} onClose={close} onSaved={saved} />
  </I18nProvider>)
  const editor = within(screen.getByRole('dialog', { name: 'Edit domain' }))
  const name = editor.getByRole('textbox', { name: 'Name' })
  const trigger = editor.getByRole('button', { name: 'Delete' })
  await user.type(name, ' 2026')
  await user.click(trigger)
  expect(screen.getByRole('dialog', { name: 'Delete this domain?' })).toHaveTextContent('Sales')
  await user.keyboard('{Escape}')
  expect(trigger).toHaveFocus()
  expect(name).toHaveValue('Sales 2026')
  expect(remove).not.toHaveBeenCalled()
  await user.click(trigger)
  const confirm = within(screen.getByRole('dialog', { name: 'Delete this domain?' }))
  await user.click(confirm.getByRole('button', { name: 'Delete' }))
  expect(remove).toHaveBeenCalledWith('domain', 2)
  expect(await confirm.findByRole('alert')).toBeVisible()
  await user.click(confirm.getByRole('button', { name: 'Cancel' }))
  expect(name).toHaveValue('Sales 2026')
  expect(saved).not.toHaveBeenCalled()
  expect(close).not.toHaveBeenCalled()
})

it('only splits mapped tables and preserves their selection and width across tabs', async () => {
  localStorage.setItem('facetivo.locale', 'en')
  const user = userEvent.setup()
  render(<I18nProvider>
    <DatasetDomainDialog domain={{ id: 'domain', name: 'Sales', kind: 'sharded', description: '', datasetCount: 0,
      sharding: { keys: ['tenant_id'], tables: {} } }} sources={[]} onClose={vi.fn()} onSaved={vi.fn()} />
  </I18nProvider>)
  const tables = screen.getByRole('tab', { name: 'Logical tables' })
  await user.click(tables)
  expect(screen.queryByRole('separator')).toBeNull()
  const name = 'sales_order_items'
  await user.type(screen.getByRole('textbox', { name: 'Logical table name' }), name)
  await user.click(screen.getByRole('button', { name: 'Add table' }))
  const handle = () => screen.getByRole('separator', { name: 'Resize Logical tables' })
  const initial = handle().getAttribute('aria-valuenow')
  handle().focus()
  await user.keyboard('{ArrowRight}')
  const changed = handle().getAttribute('aria-valuenow')
  expect(Number(changed)).toBeGreaterThan(Number(initial))
  await user.click(screen.getByRole('tab', { name: 'General' }))
  expect(screen.queryByRole('separator')).toBeNull()
  await user.click(tables)
  expect(handle()).toHaveAttribute('aria-valuenow', changed)
  expect(screen.getByRole('heading', { name })).toBeVisible()
  await user.dblClick(handle())
  expect(handle()).toHaveAttribute('aria-valuenow', initial)
})
