import { useState } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import { I18nProvider } from '@console/i18n'
import { resourceLabel } from '@console/lib/format'
import { ResourceIdentity, ResourceSearch } from './ResourceList'

function Search() {
  const [value, setValue] = useState('sales')
  return <ResourceSearch label="Search datasets" value={value} onChange={setValue} />
}

it('clears only the search text and returns focus to the input', async () => {
  const user = userEvent.setup()
  render(<I18nProvider><Search /></I18nProvider>)
  const input = screen.getByRole('textbox', { name: 'Search datasets' })
  await user.click(screen.getByRole('button', { name: 'Clear' }))
  expect(input).toHaveValue('')
  expect(input).toHaveFocus()
  await user.type(input, 'orders{Escape}')
  expect(input).toHaveValue('')
  expect(screen.queryByRole('button')).not.toBeInTheDocument()
})

it('distinguishes duplicate names in a list and when identifying an action target', () => {
  const prod = { name: 'Sales', slug: 'sales_prod' }
  const dev = { name: 'Sales', slug: 'sales_dev' }
  render(<><ResourceIdentity {...prod} /><ResourceIdentity {...dev} /><ResourceIdentity name="events" slug="events" /></>)
  expect(screen.getByText(prod.slug)).toBeVisible()
  expect(screen.getByText(dev.slug)).toBeVisible()
  expect(screen.getAllByText('events')).toHaveLength(1)
  expect(resourceLabel(prod)).toBe('Sales · sales_prod')
  expect(resourceLabel(dev)).toBe('Sales · sales_dev')
  expect(resourceLabel({ name: '', slug: 'events' })).toBe('events')
})
