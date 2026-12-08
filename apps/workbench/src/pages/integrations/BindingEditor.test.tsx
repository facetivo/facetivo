import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'
import type { ChannelBinding, ChannelBindingInput, Connector } from '@console/types'
import { BindingEditor } from './BindingEditor'

vi.mock('../../state/space', () => ({ useSpace: () => ({ homeKey: 'group-1', personal: false, canManage: true }) }))

const connector: Connector = {
  id: 'wecom-1', ownerId: 'person-1', category: 'im', kind: 'wecom', name: 'Inventory bot',
  enabled: true, status: 'connected', lastError: '', createdAt: '2026-12-01', updatedAt: '2026-12-01',
}

function mountEditor(binding?: ChannelBinding) {
  const onSave = vi.fn(async (_input: ChannelBindingInput) => {})
  const onDirtyChange = vi.fn()
  const onSavingChange = vi.fn()
  const onClose = vi.fn()
  const cache = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  function Editor() {
    const [footer, setFooter] = useState<HTMLDivElement | null>(null)
    return <>
      <BindingEditor owner={{ ownerType: 'agent', ownerId: 'agent-1', name: 'Inventory Agent' }} binding={binding}
        connectors={[connector]} endpoints={[]} kinds={['wecom']} manageConnections="/s/team/integrations/connections"
        initialSource={{ kind: 'wecom', connectionId: connector.id }} onClose={onClose} onSave={onSave}
        trigger={{ footer, onDirtyChange, onSavingChange }} />
      <div ref={setFooter} />
    </>
  }
  render(<I18nProvider><QueryClientProvider client={cache}><Editor /></QueryClientProvider></I18nProvider>)
  return { onSave, user: userEvent.setup() }
}

it('shows recurring tasks only when replies are enabled and saves only an explicit opt-in', async () => {
  localStorage.setItem('facetivo.locale', 'zh')
  const { onSave, user } = mountEditor()
  const reply = screen.getByRole('combobox', { name: '回复方式' })
  const routine = '允许群成员设置例行任务'
  expect(reply).toHaveValue('off')
  expect(screen.queryByRole('checkbox', { name: routine })).toBeNull()

  await user.type(screen.getByRole('textbox', { name: '触发器名称' }), '库存群聊')
  await user.selectOptions(reply, 'assistant')
  const checkbox = screen.getByRole('checkbox', { name: routine })
  expect(checkbox).not.toBeChecked()
  expect(checkbox).toHaveAccessibleDescription(/发起人确认后/)
  await user.click(screen.getByRole('button', { name: '保存' }))
  await waitFor(() => expect(onSave).toHaveBeenNthCalledWith(1, expect.objectContaining({
    kind: 'wecom', replyMode: 'assistant', allowRecurringReminders: false,
  })))

  await user.selectOptions(reply, 'tool')
  await user.click(checkbox)
  expect(checkbox).toBeChecked()
  await user.click(screen.getByRole('button', { name: '保存' }))
  await waitFor(() => expect(onSave).toHaveBeenNthCalledWith(2, expect.objectContaining({
    kind: 'wecom', replyMode: 'tool', allowRecurringReminders: true,
  })))
})

it('saves an existing recurring task opt-in as disabled when replies are turned off', async () => {
  const { onSave, user } = mountEditor({
    id: 'binding-1', ownerType: 'agent', ownerId: 'agent-1', kind: 'wecom', name: 'Inventory chat',
    connectionId: connector.id, enabled: true, replyMode: 'assistant', allowRecurringReminders: true,
  })
  const routine = 'Let group members schedule recurring tasks'
  expect(screen.getByRole('checkbox', { name: routine })).toBeChecked()

  await user.selectOptions(screen.getByRole('combobox', { name: 'Reply mode' }), 'off')
  expect(screen.queryByRole('checkbox', { name: routine })).toBeNull()
  await user.click(screen.getByRole('button', { name: 'Save changes' }))
  await waitFor(() => expect(onSave).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
    kind: 'wecom', replyMode: 'off', allowRecurringReminders: false,
  })))
})
