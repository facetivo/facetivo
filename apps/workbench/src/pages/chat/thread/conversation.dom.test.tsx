import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'
import { QuestionPanel } from '../composer/ChatControls'

const question = {
  id: 'q', turnId: 'turn', version: 2, question: 'Choose a destination',
  options: [{ label: 'A, B', description: 'First destination' }, { label: 'C' }],
}

it('the real React single-choice form submits only on confirmation and lets free answers override options', async () => {
  const user = userEvent.setup()
  const onAnswer = vi.fn()
  render(<I18nProvider><QuestionPanel question={question} busy={false} onAnswer={onAnswer} onSkip={() => {}} /></I18nProvider>)
  const confirm = screen.getByRole('button', { name: 'Confirm' })
  const own = screen.getByRole('textbox', { name: 'Your answer' })
  expect(confirm).toBeDisabled()
  await user.click(screen.getByRole('radio', { name: /^A, B/ }))
  expect(onAnswer).not.toHaveBeenCalled()
  expect(confirm).toBeEnabled()
  await user.click(confirm)
  expect(onAnswer).toHaveBeenLastCalledWith('A, B')
  await user.type(own, 'My destination')
  expect(screen.getByRole('radio', { name: /^A, B/ })).not.toBeChecked()
  await user.keyboard('{Control>}{Enter}{/Control}')
  expect(onAnswer).toHaveBeenCalledTimes(2)
  expect(onAnswer).toHaveBeenLastCalledWith('My destination')
})

it('the real multi-choice form preserves source order, commas and additional text without sending on selection', async () => {
  const user = userEvent.setup()
  const onAnswer = vi.fn()
  render(<I18nProvider><QuestionPanel question={{ ...question, multiple: true }} busy={false} onAnswer={onAnswer} onSkip={() => {}} /></I18nProvider>)
  await user.click(screen.getByRole('checkbox', { name: 'C' }))
  await user.click(screen.getByRole('checkbox', { name: /^A, B/ }))
  await user.type(screen.getByRole('textbox', { name: 'Your answer' }), 'Details')
  expect(onAnswer).not.toHaveBeenCalled()
  await user.click(screen.getByRole('button', { name: 'Confirm' }))
  expect(onAnswer).toHaveBeenCalledExactlyOnceWith('A, B\nC\nDetails')
})

it('unconfirmed answers lock inputs but retain explicit retry and separate cancellation without claiming success', async () => {
  const user = userEvent.setup()
  const onAnswer = vi.fn()
  const onRetry = vi.fn()
  const onCancel = vi.fn()
  render(<I18nProvider><QuestionPanel question={question} busy={false} phase="unconfirmed"
    request={{ action: 'answer', content: 'Original destination answer' }} onRetry={onRetry} onCancel={onCancel}
    onAnswer={onAnswer} onSkip={() => {}} /></I18nProvider>)
  expect(screen.getByText('Original destination answer')).toBeVisible()
  expect(screen.getByRole('textbox', { name: 'Your answer' })).toBeDisabled()
  expect(screen.getByRole('button', { name: 'Confirm' })).toBeDisabled()
  await user.click(screen.getByRole('button', { name: 'Retry the same answer' }))
  await user.click(screen.getByRole('button', { name: 'Cancel this execution' }))
  expect(onRetry).toHaveBeenCalledOnce()
  expect(onCancel).toHaveBeenCalledOnce()
  expect(onAnswer).not.toHaveBeenCalled()
})
