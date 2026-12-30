import { useState } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'
import { ResourceDirectory, ResourceDirectoryLink } from './ResourceDirectory'

function SearchableDirectory({ pending = false, error, retry = vi.fn() }: {
  pending?: boolean
  error?: string
  retry?: () => void
}) {
  const [term, setTerm] = useState('unknown')
  return <I18nProvider><MemoryRouter>
    <ResourceDirectory search={term} onSearch={setTerm} placeholder="Search" pending={pending}
      empty={term ? 'Nothing matches' : undefined} error={error} onRetry={retry}>
      {!term && <ResourceDirectoryLink href="/doc/id" name="Sales plan" icon={null} detail="Quarterly targets" current />}
    </ResourceDirectory>
  </MemoryRouter></I18nProvider>
}

it('clears a fruitless search, restores the current row and returns focus to its field', async () => {
  const user = userEvent.setup()
  render(<SearchableDirectory />)
  expect(screen.getByRole('status')).toHaveTextContent('Nothing matches')
  await user.click(screen.getByRole('button', { name: 'Clear search' }))
  expect(screen.getByRole('textbox')).toHaveValue('')
  expect(screen.getByRole('textbox')).toHaveFocus()
  const row = screen.getByRole('link', { name: 'Sales plan' })
  expect(row).toHaveAttribute('aria-current', 'page')
  expect(row).toHaveAccessibleDescription('Quarterly targets')
  await user.tab()
  expect(row).toHaveFocus()
})

it('keeps loading and failures distinct from empty results and retries with the search intact', async () => {
  const user = userEvent.setup()
  const retry = vi.fn()
  const view = render(<SearchableDirectory pending />)
  expect(screen.getByRole('status')).toHaveTextContent('Loading…')
  expect(screen.queryByText('Nothing matches')).not.toBeInTheDocument()
  view.rerender(<SearchableDirectory error="Offline" retry={retry} />)
  expect(screen.getByRole('alert')).toHaveTextContent('Offline')
  expect(screen.queryByText('Nothing matches')).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Retry loading' }))
  expect(retry).toHaveBeenCalledTimes(1)
  expect(screen.getByRole('textbox')).toHaveValue('unknown')
})
