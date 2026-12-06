import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import { I18nProvider } from '@console/i18n'
import { ContentLanguageReview } from './ContentLanguageReview'

it('groups multiple issues into one row per resource and names nested fields in the details', async () => {
  const user = userEvent.setup()
  render(<I18nProvider><ContentLanguageReview language="zh" report={{
    total: 102,
    gaps: [
      { kind: 'dataset', id: 'dataset-1', name: 'Shipments', field: 'columns[0] (packages).element.fields[0] (carrier).labels' },
      { kind: 'dataset', id: 'dataset-1', name: 'Shipments', field: 'measures[0] (delivery_total).description' },
      { kind: 'dataset', id: 'dataset-2', name: 'Shipments', field: 'columns[0] (name).labels' },
      { kind: 'dashboard', id: 'dashboard-1', name: 'Daily operations', field: 'sections[0].filters[1].name' },
    ],
  }} /></I18nProvider>)

  const report = screen.getByRole('region', { name: 'Translation check · 中文' })
  const rows = within(report).getAllByText('Shipments')
  expect(rows).toHaveLength(2)
  expect(within(report).getByText('Showing the first 4 issues. Check again after fixing these.')).toBeInTheDocument()
  expect(within(report).queryByText(/columns\[0\]|sections\[0\]/)).not.toBeInTheDocument()
  expect(rows[0].closest('details')).not.toHaveAttribute('open')

  await user.click(rows[0])
  expect(rows[0].closest('details')).toHaveAttribute('open')
  expect(rows[1].closest('details')).not.toHaveAttribute('open')
  expect(within(report).getByText('Column · packages · Array element · carrier · Display name')).toBeVisible()
  expect(within(report).getByText('Measure · delivery_total · Description')).toBeVisible()

  await user.click(within(report).getByText('Daily operations'))
  expect(within(report).getByText('Panel group 1 · Filter 2 name')).toBeVisible()
})

it('distinguishes same-named agents by owner and workspace', () => {
  render(<I18nProvider><ContentLanguageReview language="zh" report={{
    total: 2,
    gaps: [
      { kind: 'agent', id: 'owner-agent', name: 'Daily brief', field: 'name', ownerName: 'Anna' },
      { kind: 'agent', id: 'team-agent', name: 'Daily brief', field: 'starters', ownerName: 'Bo', spaceName: 'Operations' },
    ],
  }} /></I18nProvider>)

  expect(screen.getByTitle('Daily brief · Personal · Anna')).toBeVisible()
  expect(screen.getByTitle('Daily brief · Operations · Bo')).toBeVisible()
})
