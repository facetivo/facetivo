import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { Button, Field, Input } from './ui'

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
  render(<Field label="Display name" htmlFor="name" error="Name is required"><Input id="name" /></Field>)
  const input = screen.getByRole('textbox', { name: 'Display name' })
  expect(input).toHaveAccessibleDescription('Name is required')
  expect(input).toHaveAttribute('aria-invalid', 'true')
})
