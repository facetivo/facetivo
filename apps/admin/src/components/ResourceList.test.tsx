import { useState } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { IconHints } from '@console/components/IconHints'
import { IconButton, Modal } from '@console/components/ui'
import { I18nProvider } from '@console/i18n'
import { resourceLabel } from '@console/lib/format'
import { ResourceCreate, ResourceIdentity, ResourceSearch } from './ResourceList'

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

it('labels icon-only actions and shows only the current keyboard hint', async () => {
  const user = userEvent.setup()
  const add = vi.fn()
  render(<>
    <IconHints>
      <ResourceCreate label="Add user" onClick={add} />
      <ResourceCreate label="Unavailable" disabled />
      <IconButton label="Checking" loading />
      <ResourceCreate label="New dataset" />
    </IconHints>
    <IconButton label="Outside Admin" />
  </>)
  const trigger = screen.getByRole('button', { name: 'Add user' })
  expect(trigger.textContent).toBe('')
  expect(trigger).not.toHaveAttribute('title')
  expect(screen.getByRole('button', { name: 'Outside Admin' })).toHaveAttribute('title', 'Outside Admin')
  expect(screen.getByRole('button', { name: 'Checking' })).toHaveAttribute('aria-busy', 'true')
  await user.tab()
  expect(trigger).toHaveFocus()
  expect(screen.getByRole('tooltip')).toHaveTextContent('Add user')
  await user.keyboard('{Escape}')
  expect(screen.queryByRole('tooltip')).toBeNull()
  expect(trigger).toHaveFocus()
  await user.keyboard('{Enter}')
  expect(add).toHaveBeenCalledTimes(1)
  await user.tab()
  expect(screen.getByRole('tooltip')).toHaveTextContent('New dataset')
  await user.tab()
  expect(screen.queryByRole('tooltip')).toBeNull()
})

it('clears a search first, then lets Escape close the dialog', async () => {
  localStorage.setItem('facetivo.locale', 'en')
  const user = userEvent.setup()
  const close = vi.fn()
  function Search() {
    const [term, setTerm] = useState('field')
    return <I18nProvider><IconHints><Modal open title="Choose" onClose={close}>
      <ResourceSearch label="Find" value={term} onChange={setTerm} />
    </Modal></IconHints></I18nProvider>
  }
  render(<Search />)
  const search = screen.getByRole('textbox', { name: 'Find' })
  await user.click(screen.getByRole('button', { name: 'Clear' }))
  expect(search).toHaveValue('')
  expect(search).toHaveFocus()
  await user.type(search, 'amount')
  await user.keyboard('{Escape}')
  expect(search).toHaveValue('')
  expect(close).not.toHaveBeenCalled()
  await user.keyboard('{Escape}')
  expect(close).toHaveBeenCalledTimes(1)
})
