import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, expect, it, vi } from 'vitest'
import { workbenchApi as api } from '@console/lib/api'
import type { AgentHandbookSettings, GroupHandbookSettings, HandbookDefaultEntry, Preset } from '@console/types'
import { HandbookDefaultsDrawer } from './HandbookDefaultsDrawer'

vi.mock('@console/i18n', () => ({ useI18n: () => ({
  t: (key: string) => key, locale: 'en', errorText: (error: Error) => error.message, fieldText: () => ({}),
}) }))

const choices: HandbookDefaultEntry[] = [
  { id: 'playbook-inherited', title: 'Incident process', kind: 'playbook' },
  { id: 'playbook-replacement', title: 'Revenue process', kind: 'playbook' },
  { id: 'guideline-inherited', title: 'Group reporting', kind: 'guideline' },
  { id: 'guideline-add', title: 'Reviewer formatting', kind: 'guideline' },
  { id: 'brief-inherited', title: 'Business cutoff', kind: 'brief' },
]

const group: GroupHandbookSettings = {
  defaults: { playbookId: 'playbook-inherited', guidelineIds: ['guideline-inherited'], briefIds: ['brief-inherited'] },
  version: 3, entries: choices.filter((one) => one.id.endsWith('inherited')),
}

const agent: AgentHandbookSettings = {
  groupDefaults: group.defaults, effective: group.defaults, version: 4, entries: group.entries,
  overrides: { playbookMode: 'inherit', addedGuidelineIds: [], removedGuidelineIds: [], addedBriefIds: [], removedBriefIds: [] },
}

beforeEach(() => {
  vi.spyOn(api, 'listBriefs').mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 30 })
  vi.spyOn(api, 'listPresets').mockImplementation(async (query) => {
    const items = choices.filter((one): one is typeof one & { kind: Preset['kind'] } => one.kind !== 'brief' && one.kind === query?.kind)
      .map((one): Preset => ({ ...one, ownerId: 'owner', groupId: query?.home, key: one.id, body: '', enabled: true, version: 1,
        createdAt: '', updatedAt: '' }))
    return { items, total: items.length, page: 1, pageSize: 30 }
  })
})

function open(type: 'agent' | 'group') {
  const onClose = vi.fn()
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <HandbookDefaultsDrawer target={{ type, home: 'team', id: type + '-id' }} onClose={onClose} />
  </QueryClientProvider>)
  return { onClose, user: userEvent.setup() }
}

it('pins configured group documents outside the current catalog page, and selects one replacement playbook', async () => {
  vi.spyOn(api, 'groupHandbookDefaults').mockResolvedValue(group)
  const save = vi.spyOn(api, 'setGroupHandbookDefaults').mockResolvedValue(group)
  const { user, onClose } = open('group')
  const brief = await screen.findByRole('checkbox', { name: 'Business cutoff' })
  expect(brief).toBeChecked()
  await user.click(brief)
  await user.click(screen.getByRole('tab', { name: 'handbook.playbooks' }))
  await user.click(await screen.findByRole('checkbox', { name: 'Revenue process' }))
  expect(screen.getByRole('checkbox', { name: 'Incident process' })).not.toBeChecked()
  await user.click(screen.getByRole('button', { name: 'common.saveChanges' }))
  await waitFor(() => expect(save).toHaveBeenCalledWith('group-id', {
    playbookId: 'playbook-replacement', guidelineIds: ['guideline-inherited'], briefIds: [],
  }, 3))
  await waitFor(() => expect(onClose).toHaveBeenCalledOnce())
})

it('saves agent exclusions and additions as deltas and can restore playbook inheritance', async () => {
  vi.spyOn(api, 'agentHandbookDefaults').mockResolvedValue(agent)
  const save = vi.spyOn(api, 'setAgentHandbookDefaults').mockResolvedValue(agent)
  const { user } = open('agent')
  const brief = await screen.findByRole('checkbox', { name: 'Business cutoff' })
  expect(brief).toBeChecked()
  expect(brief).toHaveAccessibleDescription('handbook.groupDefault')
  await user.click(brief)
  expect(brief).not.toBeChecked()
  expect(brief).toHaveAccessibleDescription('handbook.agentExcluded')

  await user.click(screen.getByRole('tab', { name: 'handbook.playbooks' }))
  await user.click(await screen.findByRole('checkbox', { name: 'Incident process' }))
  expect(screen.getByRole('checkbox', { name: 'Incident process' })).not.toBeChecked()
  await user.click(screen.getByRole('button', { name: 'handbook.restoreGroupPlaybook' }))
  expect(screen.getByRole('checkbox', { name: 'Incident process' })).toBeChecked()

  await user.click(screen.getByRole('tab', { name: 'handbook.guidelines' }))
  const reviewer = await screen.findByRole('checkbox', { name: 'Reviewer formatting' })
  await user.click(reviewer)
  expect(reviewer).toHaveAccessibleDescription('handbook.agentAdded')
  await user.click(screen.getByRole('button', { name: 'common.saveChanges' }))
  await waitFor(() => expect(save).toHaveBeenCalledWith('agent-id', {
    playbookMode: 'inherit', addedGuidelineIds: ['guideline-add'], removedGuidelineIds: [], addedBriefIds: [], removedBriefIds: ['brief-inherited'],
  }, 4))
})
