import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, expect, it, vi } from 'vitest'
import { AuthProvider, useAuth } from './auth'
import { api, resetReaderCache } from '../lib/api'
import type { User } from '../types'

const first = { id: 'first', name: 'First', role: 'member' } as User
const second = { id: 'second', name: 'Second', role: 'member' } as User

function Probe() {
  const auth = useAuth()
  return <><span>{auth.user?.id ?? 'signed-out'}</span>
    <button onClick={() => void auth.login('second', 'test-password')}>Switch</button>
    <button onClick={() => auth.applyUser({ ...first, name: 'Renamed' })}>Rename</button>
    <button onClick={() => void auth.logout().catch(() => {})}>Sign out</button>
  </>
}

beforeEach(() => {
  resetReaderCache()
  vi.spyOn(api, 'me').mockResolvedValue({ user: first })
  vi.spyOn(api, 'authConfig').mockResolvedValue({ mode: 'standalone' } as Awaited<ReturnType<typeof api.authConfig>>)
  vi.spyOn(api, 'login').mockResolvedValue({ user: second })
  vi.spyOn(api, 'logout').mockResolvedValue()
})

it('clears protected caches before switching readers and notifies the draft owner', async () => {
  const client = new QueryClient()
  const changed = vi.fn()
  render(<QueryClientProvider client={client}><AuthProvider onIdentityChange={changed}><Probe /></AuthProvider></QueryClientProvider>)
  await screen.findByText('first')
  client.setQueryData(['private'], { body: 'First reader draft' })
  fireEvent.click(screen.getByRole('button', { name: 'Switch' }))
  await screen.findByText('second')
  expect(client.getQueryData(['private'])).toBeUndefined()
  expect(changed).toHaveBeenLastCalledWith('second')
})

it('keeps same-reader caches after a profile update and preserves identity when sign-out fails', async () => {
  const client = new QueryClient()
  render(<QueryClientProvider client={client}><AuthProvider><Probe /></AuthProvider></QueryClientProvider>)
  await screen.findByText('first')
  client.setQueryData(['private'], 'Kept')
  fireEvent.click(screen.getByRole('button', { name: 'Rename' }))
  expect(client.getQueryData(['private'])).toBe('Kept')
  vi.mocked(api.logout).mockRejectedValue(new Error('Offline'))
  fireEvent.click(screen.getByRole('button', { name: 'Sign out' }))
  await waitFor(() => expect(api.logout).toHaveBeenCalled())
  expect(screen.getByText('first')).toBeVisible()
})

it('rejects delayed protected responses from an old reader without invalidating public auth configuration', async () => {
  let respond!: (value: Response) => void
  const fetchMock = vi.fn(() => new Promise<Response>((resolve) => { respond = resolve }))
  vi.stubGlobal('fetch', fetchMock)
  const protectedRead = api.dataset('private')
  resetReaderCache()
  respond(new Response(JSON.stringify({ dataset: { id: 'private', rows: [['Old reader']] } }), { status: 200 }))
  await expect(protectedRead).rejects.toMatchObject({ name: 'AbortError' })
})
