import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'
import { adminApi as api } from '@console/lib/api'
import type { Group, User } from '@console/types'
import { DatasetDomainAccessDialog } from './DatasetDomainAccessDialog'

const account: User = {
  id: 'person', username: 'jane', email: '', name: 'Jane Chen',
  role: 'member', roleRank: 0, status: 'active', subject: '',
  hasPassword: false, mustChangePassword: false, lastLoginAt: null, createdAt: '', updatedAt: '', version: 1,
}
const group: Group = {
  id: 'group', name: 'Regional analysts', description: '', everyone: false,
  instructions: '', memberCount: 4, createdAt: '', updatedAt: '', version: 1,
}

it('searches beyond the first page, marks draft additions, and saves only from the dialog footer', async () => {
  localStorage.setItem('facetivo.locale', 'en')
  vi.spyOn(api, 'datasetDomainAccess').mockResolvedValue({ version: 3, grants: [] })
  const users = vi.spyOn(api, 'listUsers').mockImplementation(async ({ q, page = 1, pageSize = 20 }) => ({
    page, pageSize, items: q === 'jane' ? [account] : [], total: q === 'jane' ? 1 : 100,
  }))
  vi.spyOn(api, 'listGroups').mockResolvedValue({ items: [group], page: 1, pageSize: 20, total: 1 })
  const save = vi.spyOn(api, 'setDatasetDomainAccess').mockImplementation(async (_id, grants) => ({ version: 4, grants }))
  const close = vi.fn()
  const user = userEvent.setup()
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={client}><I18nProvider>
    <DatasetDomainAccessDialog domain={{ id: 'retail', name: 'Retail', description: '', datasetCount: 3, kind: 'single' }} onClose={close} />
  </I18nProvider></QueryClientProvider>)
  const dialog = within(screen.getByRole('dialog', { name: 'Domain access' }))
  const trigger = await dialog.findByRole('button', { name: 'Grant access to a person or group' })
  expect(users).not.toHaveBeenCalled()
  await user.click(trigger)
  const search = dialog.getByRole('textbox', { name: 'Search users' })
  expect(search).toHaveFocus()
  await user.type(search, 'jane')
  const result = await dialog.findByRole('button', { name: /^Jane Chen/ })
  expect(within(result).getByText('@jane')).toBeVisible()
  expect(users).toHaveBeenLastCalledWith({ q: 'jane', page: 1, pageSize: 20 })
  await user.keyboard('{ArrowDown}')
  expect(result).toHaveFocus()
  await user.keyboard('{Enter}')
  expect(result).toHaveAttribute('aria-disabled', 'true')
  expect(search).toHaveFocus()
  await user.click(dialog.getByRole('button', { name: /^Groups$/ }))
  expect(dialog.getByRole('textbox', { name: 'Search groups' })).toHaveValue('')
  await user.click(await dialog.findByRole('button', { name: 'Regional analysts' }))
  const selected = within(dialog.getByRole('list', { name: 'Domain grants' }))
  expect(selected.getByText('Jane Chen')).toBeVisible()
  expect(selected.getByText('Regional analysts')).toBeVisible()
  expect(save).not.toHaveBeenCalled()
  await user.keyboard('{Escape}')
  expect(trigger).toHaveFocus()
  expect(trigger).toHaveAttribute('aria-expanded', 'false')
  expect(close).not.toHaveBeenCalled()

  await user.click(dialog.getByRole('button', { name: 'Save changes' }))
  expect(save).toHaveBeenCalledWith('retail', [
    { principalType: 'user', principalId: account.id, name: account.name },
    { principalType: 'group', principalId: group.id, name: group.name },
  ], 3)
})
