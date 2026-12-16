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
