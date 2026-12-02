import { useState } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'
import type { ProjectedMessage } from '../state/conversationProjection'
import { makeOptimistic } from '../state/conversationStore'
vi.mock('@assistant-ui/react', () => ({
  ThreadPrimitive: { Unstable_MessageById: ({ messageId }: { messageId: string }) => <p>{messageId}</p> },
  ActionBarPrimitive: {}, MessagePrimitive: {}, MessagePartPrimitive: {}, useAuiState: vi.fn(),
}))
import { ConversationThread } from './ConversationThread'

it('share checkboxes support Tab focus and Space toggling to select full or partial turns without a mouse', async () => {
  const user = userEvent.setup()
  const messages: ProjectedMessage[] = [{ id: 'q', role: 'user', content: [], actionable: false,
    source: { ...makeOptimistic('c', 'q', 'Question'), turnId: 't' } }]
  function Thread() {
    const [picked, setPicked] = useState<Set<string>>(() => new Set())
    return <I18nProvider><ConversationThread messages={messages} tools={[]} onOpenPage={() => {}} onRate={() => {}}
      selection={{ picked, toggle: (id) => setPicked((previous) => previous.has(id) ? new Set() : new Set([id])) }} /></I18nProvider>
  }
  render(<Thread />)
  const checkbox = screen.getByRole('checkbox', { name: 'Question' })
  await user.tab()
  expect(checkbox).toHaveFocus()
  await user.keyboard(' ')
  expect(checkbox).toBeChecked()
  await user.keyboard(' ')
  expect(checkbox).not.toBeChecked()
  await user.click(screen.getByText('q'))
  expect(checkbox).toBeChecked()
  expect(screen.getByRole('group', { name: 'Question' })).toHaveFocus()
  await user.keyboard(' ')
  expect(checkbox).not.toBeChecked()
})
