import { fireEvent, render, screen } from '@testing-library/react'
import { useState } from 'react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { Button, Field, Input } from './ui'
import { I18nProvider } from '../i18n'
import { validateFields } from '../lib/validation'

it('the real Button shared by both apps supports keyboard activation and blocks duplicate actions while loading', async () => {
  const user = userEvent.setup()
  const onClick = vi.fn()
  const { rerender } = render(<Button onClick={onClick}>Save</Button>)
  await user.tab()
  expect(screen.getByRole('button', { name: 'Save' })).toHaveFocus()
  await user.keyboard('{Enter}')
  expect(onClick).toHaveBeenCalledOnce()
  rerender(<Button loading onClick={onClick}>Save</Button>)
  expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
  await user.click(screen.getByRole('button', { name: 'Save' }))
  expect(onClick).toHaveBeenCalledOnce()
})

it('the real Field/Input shared by both apps associates labels and error descriptions with inputs', () => {
  render(<I18nProvider><Field label="Display name" htmlFor="name" error="Name is required"><Input id="name" /></Field></I18nProvider>)
  const input = screen.getByRole('textbox', { name: 'Display name' })
  expect(input).toHaveAccessibleDescription('Name is required')
  expect(input).toHaveAttribute('aria-invalid', 'true')
})

it('shows required and format feedback on the field and keeps controlled edits after rejection', async () => {
  const user = userEvent.setup()
  const save = vi.fn()
  function TestForm() {
    const [value, setValue] = useState('')
    return <form noValidate onSubmit={(event) => {
      event.preventDefault()
      if (validateFields(event.currentTarget)) save(value)
    }}>
      <Field label="Email"><Input required type="email" value={value} onChange={(event) => setValue(event.target.value)} /></Field>
      <Button type="submit">Save</Button>
    </form>
  }
  render(<I18nProvider><TestForm /></I18nProvider>)
  const email = screen.getByRole('textbox', { name: 'Email' })
  expect(email).not.toHaveAttribute('aria-invalid', 'true')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  expect(email).toHaveFocus()
  expect(email).toHaveAccessibleDescription(/required/)
  expect(save).not.toHaveBeenCalled()
  fireEvent.input(email, { target: { value: 'wrong' } })
  expect(await screen.findByText('Enter a valid email address.')).toBeVisible()
  expect(email).toHaveValue('wrong')
  await user.clear(email)
  await user.type(email, 'valid@example.org')
  expect(email).not.toHaveAttribute('aria-invalid', 'true')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  expect(save).toHaveBeenCalledWith('valid@example.org')
})
