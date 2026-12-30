import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { I18nProvider } from '../i18n'
import { ApiError, workbenchApi as api } from '../lib/api'
import { AuthProvider } from '../state/auth'
import { PasswordScreen, SignInScreen } from './AccountScreen'

function signIn() {
  vi.spyOn(api, 'me').mockRejectedValue(new Error('Signed out'))
  const toggleTheme = vi.fn()
  render(<QueryClientProvider client={new QueryClient()}>
    <I18nProvider>
      <AuthProvider api={api}>
        <SignInScreen app="workbench" theme="light" toggleTheme={toggleTheme} />
      </AuthProvider>
    </I18nProvider>
  </QueryClientProvider>)
  return toggleTheme
}

it('asks for credentials only after a successful standalone configuration response', async () => {
  const user = userEvent.setup()
  vi.spyOn(api, 'authConfig').mockRejectedValueOnce(new Error('Offline'))
    .mockResolvedValueOnce({ mode: 'external', loginUrl: '/external', logoutUrl: '' })
  signIn()
  expect(await screen.findByRole('alert')).toBeVisible()
  expect(screen.queryByLabelText('Password')).toBeNull()
  await user.click(screen.getByRole('button', { name: 'Retry' }))
  expect(await screen.findByRole('button', { name: 'Continue' })).toBeVisible()
  expect(screen.queryByLabelText('Password')).toBeNull()
})

it('keeps input when revealing the password, changing preferences and recovering from a failed sign-in', async () => {
  const user = userEvent.setup()
  vi.spyOn(api, 'authConfig').mockResolvedValue({ mode: 'standalone', loginUrl: '', logoutUrl: '' })
  const login = vi.spyOn(api, 'login').mockRejectedValue(new ApiError(401, { code: 'invalid_credentials', message: 'Invalid' }))
  const toggleTheme = signIn()
  const identifier = await screen.findByLabelText('Username or email')
  const password = screen.getByLabelText('Password')
  await user.click(screen.getByRole('button', { name: 'Sign in' }))
  expect(identifier).toHaveFocus()
  expect(identifier).toHaveAccessibleDescription('This field is required.')
  await user.click(screen.getByRole('button', { name: /中文/ }))
  expect(identifier).toHaveAccessibleDescription('请填写此项。')
  await user.click(screen.getByRole('button', { name: /English/ }))
  await user.type(identifier, 'first')
  await user.type(password, 'entered')
  expect(password).toHaveAttribute('type', 'password')
  await user.click(screen.getByRole('button', { name: 'Show Password' }))
  expect(password).toHaveAttribute('type', 'text')
  await user.click(screen.getByRole('button', { name: 'Hide Password' }))
  await user.click(screen.getByRole('button', { name: 'Dark' }))
  expect(toggleTheme).toHaveBeenCalledOnce()
  expect(login).not.toHaveBeenCalled()
  await user.click(screen.getByRole('button', { name: 'Sign in' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('do not match')
  expect(login).toHaveBeenCalledExactlyOnceWith('first', 'entered')
  await user.click(screen.getByRole('button', { name: /中文/ }))
  expect(screen.getByLabelText('用户名或邮箱')).toHaveValue('first')
  expect(screen.getByLabelText('密码')).toHaveValue('entered')
  expect(screen.getByRole('alert')).not.toHaveTextContent('do not match')
  await user.type(password, '1')
  expect(screen.queryByRole('alert')).toBeNull()
})

it('validates replacement passwords and retains the current password error until that field is corrected', async () => {
  const user = userEvent.setup()
  const change = vi.fn().mockRejectedValue(new ApiError(400, {
    code: 'validation_failed', message: 'Invalid', fields: { currentPassword: 'That is not your current password.' },
  }))
  render(<I18nProvider>
    <PasswordScreen app="admin" theme="light" toggleTheme={vi.fn()} changePassword={change} />
  </I18nProvider>)
  const current = screen.getByLabelText('Current password')
  const next = screen.getByLabelText('New password')
  const confirm = screen.getByLabelText('Confirm new password')
  const submit = screen.getByRole('button', { name: 'Change password' })
  expect(next).toHaveAccessibleDescription('At least 8 characters.')
  await user.type(current, 'old')
  await user.type(next, 'replacement')
  await user.type(confirm, 'replace')
  await user.click(submit)
  expect(change).not.toHaveBeenCalled()
  expect(confirm).toHaveFocus()
  await user.type(confirm, 'ment')
  await user.click(submit)
  expect(change).toHaveBeenCalledExactlyOnceWith('old', 'replacement')
  expect(current).toHaveAccessibleDescription('That is not your current password.')
  await user.type(next, '1')
  expect(current).toHaveAccessibleDescription('That is not your current password.')
  await user.type(current, '1')
  expect(current).not.toHaveAccessibleDescription()
})
