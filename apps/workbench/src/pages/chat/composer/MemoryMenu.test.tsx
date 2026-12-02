import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'
import MemoryMenu from './MemoryMenu'

it('the memory menu supports keyboard entry, arrow navigation, selection and Escape focus restoration', async () => {
  const user = userEvent.setup()
  const onOpen = vi.fn()
  render(<I18nProvider><MemoryMenu hasConversation onOpen={onOpen} /></I18nProvider>)
  const trigger = screen.getByRole('button')
  trigger.focus()
  await user.keyboard('{ArrowDown}')
  const items = screen.getByRole('dialog', { name: 'More actions' }).querySelectorAll('button')
  expect(items[0]).toHaveFocus()
  await user.keyboard('{ArrowDown}{Enter}')
  expect(onOpen).toHaveBeenCalledExactlyOnceWith('memory')
  expect(trigger).toHaveFocus()
  await user.keyboard('{ArrowDown}{Escape}')
  expect(screen.queryByRole('dialog')).toBeNull()
  expect(trigger).toHaveFocus()
})
