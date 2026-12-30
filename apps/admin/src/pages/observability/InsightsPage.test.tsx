import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useNavigate } from 'react-router-dom'
import { beforeEach, expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'
import { adminApi as api } from '@console/lib/api'
import type { Insights, TokenReport, UsageScope } from '@console/types'
import { ToastProvider } from '@console/state/toast'
import { RolesProvider } from '../../state/roles'
import { UsersPage } from '../people/UsersPage'
import { ActivityOverview } from './ActivityOverview'
import { InsightsPage } from './InsightsPage'
import { QueryLogPage } from './QueryLogPage'
import { activityRange, fillDays, localDay } from './insightsRange'

const grants = new Set<string>()
vi.mock('@console/state/auth', () => ({ useAuth: () => ({ can: (grant: string) => grants.has(grant) }) }))
const at = '2025-03-26T11:00:00.000Z'
const tokenAccount = { actorId: 'person1', name: 'Dale Turner', username: 'river' }
const counts = {
  requests: 32, promptTokens: 8000, completionTokens: 2000, totalTokens: 10000,
  cachedTokens: 5010, cacheWriteTokens: 120, summaryTokens: 620, titleTokens: 50,
}
function tokens(actor?: string): TokenReport {
  return {
    actor: actor ? tokenAccount : undefined, totals: counts,
    days: [{ ...counts, date: '2025-03-25' }], total: actor ? 1 : 16,
    items: [{ ...counts, ...(actor ? { modelId: 'qwen4' } : { account: tokenAccount }) }],
  }
}
const reach = { people: 1, visits: 2, count: 3 }
const sample: Insights = {
  totals: { people: 1, visits: 2, views: 4, clicks: 3, visibleMs: 30000 },
  days: [],
  entities: [{ entity: 'dataset', people: 1, visits: 2, views: 4, dwellP50Ms: 2000, dwellP90Ms: null, dwellAvgMs: 4000 }],
  actions: [{ target: 'dataset.analysis', ...reach }],
  journey: { ...reach, branches: [{ ...reach, step: 'dataset', next: 'dataset.analysis' }], previous: [] },
  conversations: { conversations: 1, withQueries: 1, queries: 2, failed: 1, sqlPerConversation: 2, p90SqlPerConversation: 2 },
  failures: [{ dataset: 'accounts, orders', total: 2, failed: 1 }],
}

function report(scope: UsageScope) {
  if (!scope.path) return sample
  const steps = scope.path.split('>')
  return {
    ...sample, journey: { ...reach,
      previous: [{ ...reach, step: 'dataset_list', next: steps[0] }],
      branches: [{ ...reach, step: steps.at(-1)!, next: steps.length === 1 ? 'dataset.analysis' : '' }],
    },
  }
}

function BrowserBack() {
  const navigate = useNavigate()
  return <button type="button" onClick={() => navigate(-1)}>Browser back</button>
}

function mount(start: string) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  render(<QueryClientProvider client={client}><I18nProvider><MemoryRouter initialEntries={[start]}>
    <BrowserBack />
    <Routes>
      <Route path="/users" element={<ToastProvider><RolesProvider><UsersPage /></RolesProvider></ToastProvider>} />
      <Route path="/overview" element={<ActivityOverview />} />
      <Route path="/query-log" element={<ToastProvider><QueryLogPage /></ToastProvider>} />
      <Route path="/insights" element={<InsightsPage />} />
      <Route path="/insights/person/:actorId" element={<InsightsPage />} />
    </Routes>
  </MemoryRouter></I18nProvider></QueryClientProvider>)
  return userEvent.setup()
}

beforeEach(() => {
  localStorage.setItem('facetivo.locale', 'en')
  grants.clear()
  grants.add('analytics:read')
  vi.spyOn(api, 'insights').mockImplementation(async scope => report(scope))
  vi.spyOn(api, 'activityOverview').mockResolvedValue(sample)
  vi.spyOn(api, 'tokenUsage').mockImplementation(async ({ actor }) => tokens(actor))
  vi.spyOn(api, 'people').mockResolvedValue({
    total: 1, items: [{ actorId: 'person1', name: 'river', visits: 2, views: 4, clicks: 3, matches: 3, lastSeen: at }],
  })
  vi.spyOn(api, 'personDetail').mockImplementation(async (actorId, scope) => ({ ...report(scope), actorId, name: 'river' }))
  vi.spyOn(api, 'sessions').mockResolvedValue({
    total: 1, items: [{ sessionId: 'visit1', visitId: 'event1', events: 55, views: 12, matches: 1, firstMatch: 46,
      visibleMs: 20000, startedAt: at, endedAt: at, preview: ['dataset', 'dataset.analysis'] }],
  })
  vi.spyOn(api, 'sessionSequence').mockResolvedValue({
    total: 55, items: [
      { occurredAt: at, name: 'page.view', entity: 'dataset', props: {}, matched: false, inPath: true },
      { occurredAt: at, name: 'ui.click', entity: 'dataset', props: { target: 'dataset.analysis' }, matched: true, inPath: true },
    ],
  })
})

it('keeps the home summary lightweight and links a local calendar day to the same cutoff', async () => {
  const user = mount('/overview')
  const days = await screen.findAllByRole('link', { name: /Active users .*Visits .*Views/ })
  expect(days).toHaveLength(7)
  expect(api.insights).not.toHaveBeenCalled()
  expect(screen.queryByRole('link', { name: /^Visits/ })).toBeNull()
  expect(screen.queryByRole('link', { name: /accounts, orders/ })).toBeNull()
  const { to } = vi.mocked(api.activityOverview).mock.calls[0][0]
  await user.click(days[6])
  await screen.findByRole('tab', { name: 'Paths' })
  const scope = vi.mocked(api.insights).mock.calls[0][0]
  expect(scope.to).toBe(to)
  expect(localDay(new Date(scope.from))).toBe(localDay(new Date(to)))
  expect(new Date(scope.from).getHours()).toBe(0)
})

it('switches the daily series without refetching and restores it after inspecting a day', async () => {
  const user = mount('/overview')
  const selector = await screen.findByRole('combobox', { name: 'Metric' })
  const days = screen.getAllByRole('link', { name: /Active users .*Visits .*Views/ })
  expect(selector).toHaveValue('visits')
  await user.selectOptions(selector, 'people')
  expect(days[1].getAttribute('href')).toContain('tab=path')
  await user.selectOptions(selector, 'views')
  expect(days[1].getAttribute('href')).toContain('tab=pages')
  expect(api.activityOverview).toHaveBeenCalledTimes(1)
  const snapshot = vi.mocked(api.activityOverview).mock.calls[0][0]
  days[0].focus()
  await user.keyboard('{ArrowRight}')
  expect(days[1]).toHaveFocus()
  await user.keyboard('{ArrowLeft}')
  expect(days[0]).toHaveFocus()
  await user.keyboard('{Enter}')
  expect(await screen.findByRole('tab', { name: 'Pages' })).toHaveAttribute('aria-selected', 'true')
  expect(vi.mocked(api.insights).mock.calls[0][0].from).toBe(snapshot.from)
  await user.click(screen.getByRole('button', { name: 'Browser back' }))
  expect(await screen.findByRole('combobox', { name: 'Metric' })).toHaveValue('views')
  expect(screen.getAllByRole('link', { name: /Active users .*Visits .*Views/ })[0]).toHaveFocus()
  expect(api.activityOverview).toHaveBeenCalledTimes(1)
})

it('compares consecutive completed days and identifies the unfinished day without comparing it', async () => {
  const cutoff = new Date(2025, 2, 26, 9, 15).toISOString()
  vi.mocked(api.activityOverview).mockResolvedValue({
    ...sample, days: [12, 0, 3].map((visits, i) => ({
      date: `2025-03-${24 + i}`, visits, people: 1, views: 1, clicks: 1,
    })),
  })
  const user = mount('/overview?at=' + cutoff)
  const trend = within(await screen.findByRole('region', { name: 'Daily activity' }))
  const days = trend.getAllByRole('link')
  expect(trend.getByText('−12 vs Mar 24')).toBeVisible()
  days[0].focus()
  await user.keyboard('{End}')
  expect(days[6]).toHaveFocus()
  expect(trend.getByText('As of 09:15')).toBeVisible()
  expect(trend.queryByText(/ vs /)).toBeNull()
  await user.keyboard('{ArrowLeft}{ArrowLeft}')
  expect(trend.getByText('+12 vs Mar 23')).toBeVisible()
  await user.keyboard('{Home}')
  expect(days[0]).toHaveFocus()
  expect(trend.queryByText(/ vs /)).toBeNull()
})

it('accounts for unlisted failures and keeps the original cutoff after inspecting failed statements', async () => {
  grants.add('data:datasources:update')
  vi.mocked(api.activityOverview).mockResolvedValue({
    ...sample, conversations: { ...sample.conversations, queries: 30, failed: 10 },
    failures: ['sales', 'warehouse', 'retention', 'orders'].map((dataset, i) => ({ dataset, total: 5, failed: 4 - i })),
  })
  const list = vi.spyOn(api, 'listAuditQueries').mockResolvedValue({ items: [], total: 0 })
  const user = mount('/overview')
  expect(await screen.findByText('9 of 10 failures shown')).toBeVisible()
  const { from, to } = vi.mocked(api.activityOverview).mock.calls[0][0]
  await user.click(screen.getByRole('link', { name: /warehouse/ }))
  expect(await screen.findByText('warehouse')).toBeVisible()
  expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ from, to, target: 'warehouse', status: 'failed' }))
  await user.click(screen.getByRole('button', { name: 'Browser back' }))
  expect(await screen.findByRole('link', { name: /warehouse/ })).toBeVisible()
  expect(api.activityOverview).toHaveBeenCalledTimes(1)
  expect(screen.getByRole('link', { name: 'All failed queries' })).toHaveAttribute('href',
    '/query-log?' + new URLSearchParams({ from, to, status: 'failed' }))
})

it('drills in both directions without requesting identities or raw visits for aggregate readers', async () => {
  const user = mount('/insights?tab=users')
  await user.click(await screen.findByRole('tab', { name: 'Pages' }))
  await user.click(screen.getByRole('button', { name: /Dataset details/ }))
  await user.click(await screen.findByRole('button', { name: 'Previous step' }))
  await user.click(screen.getByRole('button', { name: /Dataset list/ }))
  await waitFor(() => expect(api.insights).toHaveBeenLastCalledWith(expect.objectContaining({ path: 'dataset_list>dataset' })))
  await screen.findByRole('button', { name: 'Keep path through Dataset list' })
  expect(screen.getByRole('button', { name: 'Previous step' })).toHaveAttribute('aria-pressed', 'true')
  await user.click(screen.getByRole('button', { name: 'Next step' }))
  await user.click(await screen.findByRole('button', { name: /No later step/ }))
  await waitFor(() => expect(api.insights).toHaveBeenLastCalledWith(expect.objectContaining({ path: 'dataset_list>dataset', end: true })))
  expect(screen.queryByRole('tab', { name: 'Users' })).toBeNull()
  expect(screen.queryByRole('tab', { name: 'Token usage' })).toBeNull()
  expect(screen.queryByRole('tab', { name: 'Visits' })).toBeNull()
  expect(api.people).not.toHaveBeenCalled()
  expect(api.sessions).not.toHaveBeenCalled()
  expect(api.sessionSequence).not.toHaveBeenCalled()
})

it('keeps the selected path and dates through user search, visit details and return navigation', async () => {
  grants.add('analytics:people')
  grants.add('analytics:sessions')
  const user = mount('/insights?tab=users&days=30&path=dataset%3Edataset.analysis')
  await user.type(await screen.findByRole('textbox', { name: 'Search by username' }), 'riv')
  await waitFor(() => expect(api.people).toHaveBeenLastCalledWith(expect.objectContaining({ q: 'riv' })))
  const scope = vi.mocked(api.insights).mock.calls[0][0]
  expect(scope.path).toBe('dataset>dataset.analysis')
  const name = await screen.findByRole('link', { name: /river/ })
  expect(name.getAttribute('href')).not.toContain('riv')
  await user.click(name)
  await user.click(await screen.findByRole('button', { name: /Dataset details.*Open analysis/ }))
  const details = within(await screen.findByRole('dialog'))
  expect(await details.findByText('Matching path')).toBeVisible()
  expect(api.sessionSequence).toHaveBeenCalledWith('visit1', {
    ...scope, visit: 'event1', actor: 'person1', offset: 40, pageSize: 40,
  })
  await user.keyboard('{Escape}')
  await user.click(await screen.findByRole('link', { name: 'Back to users' }))
  expect(await screen.findByRole('textbox', { name: 'Search by username' })).toHaveValue('riv')
})

it('blocks direct links to an account without the people grant', () => {
  mount('/insights/person/person1')
  expect(screen.getByText('Access to individual activity required')).toBeVisible()
  expect(api.personDetail).not.toHaveBeenCalled()
  expect(api.sessions).not.toHaveBeenCalled()
})

it('links failed targets with exact bounds only when the query log is readable', async () => {
  grants.add('data:datasources:update')
  mount('/insights?tab=queries')
  const link = await screen.findByRole('link', { name: /accounts, orders/ })
  const params = new URL(link.getAttribute('href')!, 'http://localhost').searchParams
  const { from, to } = vi.mocked(api.insights).mock.calls[0][0]
  expect(Object.fromEntries(params)).toEqual({ from, to, status: 'failed', target: 'accounts, orders' })
})

it('fills gaps and clips a selected calendar day at the snapshot', () => {
  const now = new Date(2026, 2, 10, 12, 30).toISOString()
  const range = activityRange(new URLSearchParams('days=7'), now)
  const days = fillDays(range.period, [{ date: '2026-03-06', visits: 1, people: 1, views: 1, clicks: 0 }])
  expect(days.map(d => d.visits)).toEqual([0, 0, 1, 0, 0, 0, 0])
  const selected = activityRange(new URLSearchParams('date=2026-03-08'), now)
  expect(selected.period.from).toBe(new Date(2026, 2, 8).toISOString())
  expect(selected.period.to).toBe(new Date(2026, 2, 9).toISOString())
  expect(activityRange(new URLSearchParams('date=2026-03-10'), now).period.to).toBe(now)
})

it('changes the calendar day without losing a path and clears it with a preset', async () => {
  const user = mount('/insights?at=' + at + '&path=dataset')
  await screen.findByRole('tab', { name: 'Paths' })
  const day = screen.getByLabelText('Choose a day')
  expect(day).toHaveAttribute('type', 'date')
  expect(day).toHaveAttribute('max', localDay(new Date(at)))
  fireEvent.change(day, { target: { value: '2025-03-09' } })
  await waitFor(() => expect(api.insights).toHaveBeenLastCalledWith(expect.objectContaining({
    path: 'dataset', from: new Date(2025, 2, 9).toISOString(), to: new Date(2025, 2, 10).toISOString(),
  })))
  await user.click(screen.getByRole('button', { name: 'Last 30 days' }))
  await waitFor(() => expect(api.insights).toHaveBeenLastCalledWith(expect.objectContaining({ path: 'dataset', to: at })))
  expect(screen.getByLabelText('Choose a day')).toHaveValue('')
})

it('restores the source visit list after opening the user and switching reports', async () => {
  grants.add('analytics:sessions')
  grants.add('analytics:people')
  vi.mocked(api.sessions).mockResolvedValue({
    total: 16, items: [{ sessionId: 'visit16', visitId: 'event16', events: 1, views: 1, matches: 1, firstMatch: 0,
      actorId: 'person1', name: 'river', visibleMs: null, startedAt: at, endedAt: at, preview: ['dataset'] }],
  })
  const user = mount('/insights?tab=sessions&path=dataset&days=7&page=2')
  await user.click(await screen.findByRole('button', { name: /river.*Dataset details/ }))
  await user.click(await within(screen.getByRole('dialog')).findByRole('link', { name: 'river' }))
  await user.click(await screen.findByRole('link', { name: /Page views/ }))
  await user.click(await screen.findByRole('link', { name: 'Back to visits' }))
  expect(await screen.findByRole('tab', { name: 'Visits' })).toHaveAttribute('aria-selected', 'true')
  expect(await screen.findByRole('button', { name: /river.*Dataset details/ })).toBeVisible()
  expect(api.sessions).toHaveBeenCalledWith(expect.objectContaining({ path: 'dataset', offset: 15, actor: undefined }))
})

it('preserves username search on browser back', async () => {
  grants.add('analytics:people')
  grants.add('analytics:sessions')
  const user = mount('/insights?tab=users')
  await user.type(await screen.findByRole('textbox', { name: 'Search by username' }), 'riv')
  await waitFor(() => expect(api.people).toHaveBeenLastCalledWith(expect.objectContaining({ q: 'riv' })))
  await user.click(await screen.findByRole('link', { name: /river/ }))
  await screen.findByRole('link', { name: 'Back to users' })
  await user.click(screen.getByRole('button', { name: 'Browser back' }))
  expect(await screen.findByRole('textbox', { name: 'Search by username' })).toHaveValue('riv')
})

it('recovers an out-of-range visit page after the list shrinks', async () => {
  grants.add('analytics:sessions')
  mount('/insights?tab=sessions&page=9&path=dataset')
  await screen.findByRole('button', { name: /Dataset details.*Open analysis/ })
  expect(api.sessions).toHaveBeenLastCalledWith(expect.objectContaining({ offset: 0, path: 'dataset' }))
  expect(api.people).not.toHaveBeenCalled()
})

it('restores the filtered account directory even with only the individual usage grant', async () => {
  grants.clear()
  grants.add('analytics:people')
  vi.spyOn(api, 'roles').mockResolvedValue({ items: [] })
  vi.spyOn(api, 'listUsers').mockResolvedValue({
    items: [{
      id: 'person1', username: 'river', email: '', name: 'River', role: 'member', roleRank: 0,
      status: 'active', subject: '', hasPassword: false, mustChangePassword: false,
      lastLoginAt: null, createdAt: at, updatedAt: at, version: 1,
    }],
    total: 1, page: 1, pageSize: 20,
  })
  const user = mount('/users')
  await user.type(await screen.findByRole('textbox', { name: 'Search users' }), 'riv')
  await waitFor(() => expect(api.listUsers).toHaveBeenLastCalledWith(expect.objectContaining({ q: 'riv' })))
  await user.selectOptions(screen.getByRole('combobox', { name: 'Filter by status' }), 'active')
  const link = await screen.findByRole('link', { name: 'Insights · @river' })
  expect(link.getAttribute('href')).not.toContain('riv')
  await user.click(link)
  expect(await screen.findByRole('tab', { name: 'Paths' })).toHaveAttribute('aria-selected', 'true')
  expect(screen.queryByRole('tab', { name: 'Visits' })).toBeNull()
  expect(api.insights).not.toHaveBeenCalled()
  expect(api.sessions).not.toHaveBeenCalled()
  await user.click(screen.getByRole('link', { name: 'Back to users' }))
  expect(await screen.findByRole('textbox', { name: 'Search users' })).toHaveValue('riv')
  expect(screen.getByRole('combobox', { name: 'Filter by status' })).toHaveValue('active')
})

it('opens token usage at the overview cutoff independently of visits', async () => {
  grants.add('analytics:people')
  const user = mount('/overview')
  await user.click(await screen.findByRole('link', { name: 'Token usage' }))
  await screen.findByRole('table', { name: 'Usage by user' })
  expect(api.tokenUsage).toHaveBeenCalledWith({ ...vi.mocked(api.activityOverview).mock.calls[0][0],
    offset: 0, pageSize: 15, sort: 'total', dir: 'desc' })
  expect(api.insights).not.toHaveBeenCalled()
  expect(api.people).not.toHaveBeenCalled()
})

it('does not request token usage on a direct link without the people grant', () => {
  mount('/insights?tab=tokens')
  expect(screen.getByText('Access to individual activity required')).toBeVisible()
  expect(api.tokenUsage).not.toHaveBeenCalled()
  expect(api.insights).not.toHaveBeenCalled()
})

it('keeps account filters, snapshot, sort and page when returning from a model breakdown', async () => {
  grants.clear()
  grants.add('analytics:people')
  const user = mount('/insights?at=' + at + '&path=dataset')
  const table = within(await screen.findByRole('table', { name: 'Usage by user' }))
  expect(screen.queryByRole('tab', { name: 'Paths' })).toBeNull()
  expect(table.getByRole('columnheader', { name: 'Total tokens' })).toHaveAttribute('aria-sort', 'descending')
  expect(table.getByText('10,000')).toBeVisible()
  expect(table.getByText('5,010')).toBeVisible()
  expect(table.getByText('100%')).toBeVisible()
  await user.click(table.getByRole('button', { name: 'Output' }))
  await user.click(table.getByRole('button', { name: 'Output' }))
  await user.click(await screen.findByRole('button', { name: 'Next page' }))
  await waitFor(() => expect(api.tokenUsage).toHaveBeenLastCalledWith(expect.objectContaining({ offset: 15, sort: 'output', dir: 'asc' })))
  await user.type(screen.getByRole('textbox', { name: 'Search by name or username' }), 'riv')
  await waitFor(() => expect(api.tokenUsage).toHaveBeenLastCalledWith(expect.objectContaining({ offset: 0, q: 'riv' })))
  expect(await screen.findByText('Totals reflect matching users')).toBeVisible()
  await user.click(await screen.findByRole('button', { name: 'Next page' }))
  const person = await screen.findByRole('link', { name: /Dale Turner/ })
  expect(person.getAttribute('href')).not.toContain('riv')
  expect(person.getAttribute('href')).not.toContain('path=')
  await user.click(person)
  expect(await screen.findByRole('heading', { name: 'Dale Turner' })).toBeVisible()
  expect(within(screen.getByRole('table', { name: 'Usage by model' })).getByText('qwen4')).toBeVisible()
  expect(api.tokenUsage).toHaveBeenLastCalledWith(expect.objectContaining({ actor: 'person1', q: undefined, offset: 0, to: at }))
  await user.click(screen.getByRole('link', { name: 'Back to usage by user' }))
  expect(await screen.findByRole('textbox', { name: 'Search by name or username' })).toHaveValue('riv')
  expect(await screen.findByText('2 / 2')).toBeVisible()
  expect(screen.getByRole('columnheader', { name: 'Output' })).toHaveAttribute('aria-sort', 'ascending')
  expect(api.insights).not.toHaveBeenCalled()
  expect(api.personDetail).not.toHaveBeenCalled()
  expect(api.sessions).not.toHaveBeenCalled()
})

it('restores the account search for the previous range on browser Back', async () => {
  grants.add('analytics:people')
  const user = mount('/insights?tab=tokens&at=' + at)
  const search = await screen.findByRole('textbox', { name: 'Search by name or username' })
  await user.type(search, 'river')
  await waitFor(() => expect(api.tokenUsage).toHaveBeenLastCalledWith(expect.objectContaining({ q: 'river' })))
  await user.click(screen.getByRole('button', { name: 'Last 30 days' }))
  await user.clear(search)
  await user.type(search, 'dale')
  await waitFor(() => expect(api.tokenUsage).toHaveBeenLastCalledWith(expect.objectContaining({ q: 'dale' })))
  await user.click(screen.getByRole('button', { name: 'Browser back' }))
  expect(screen.getByRole('button', { name: 'Last 7 days' })).toHaveAttribute('aria-pressed', 'true')
  expect(search).toHaveValue('river')
})

it('fills idle days and drills into one local day without carrying path or paging filters', async () => {
  grants.add('analytics:people')
  const user = mount('/insights?tab=tokens&at=' + at + '&days=7&page=2&path=dataset')
  const chart = within(await screen.findByRole('region', { name: 'Daily usage' }))
  const days = chart.getAllByRole('button')
  expect(days).toHaveLength(7)
  const day = chart.getByRole('button', { name: /2025-03-25, 10,000 tokens, 8,000 input, 2,000 output/ })
  days[0].focus()
  await user.keyboard('{End}{ArrowLeft}')
  expect(days[5]).toHaveFocus()
  expect(days[0]).toHaveAccessibleName(/0 tokens/)
  await user.click(day)
  await waitFor(() => expect(api.tokenUsage).toHaveBeenLastCalledWith(expect.objectContaining({
    from: new Date(2025, 2, 25).toISOString(), to: new Date(2025, 2, 26).toISOString(), offset: 0,
  })))
  await screen.findByRole('table')
  expect(screen.queryByRole('region', { name: 'Daily usage' })).toBeNull()
  await user.click(screen.getByRole('button', { name: 'Last 90 days' }))
  expect(within(await screen.findByRole('region', { name: 'Daily usage' })).getAllByRole('button')).toHaveLength(90)
  await user.click(screen.getByRole('button', { name: 'Refresh' }))
  await waitFor(() => expect(vi.mocked(api.tokenUsage).mock.calls.at(-1)?.[0].to).not.toEqual(at))
})

it('recovers from a failed token request, stale page and search with no matching accounts', async () => {
  grants.add('analytics:people')
  vi.mocked(api.tokenUsage).mockRejectedValueOnce(new Error('offline')).mockImplementation(async ({ q }) =>
    q ? { ...tokens(), total: 0, items: [], days: [] } : { ...tokens(), total: 1 })
  const user = mount('/insights?tab=tokens&page=40')
  await user.click(await screen.findByRole('button', { name: 'Retry' }))
  await screen.findByRole('link', { name: /Dale Turner/ })
  expect(api.tokenUsage).toHaveBeenLastCalledWith(expect.objectContaining({ offset: 0 }))
  const search = screen.getByRole('textbox', { name: 'Search by name or username' })
  await user.type(search, 'missing')
  expect(await screen.findByText('No matching records')).toBeVisible()
  expect(screen.queryByRole('table')).toBeNull()
  await user.keyboard('{Escape}')
  expect(await screen.findByRole('link', { name: /Dale Turner/ })).toBeVisible()
})
