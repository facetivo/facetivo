import { expect, it } from 'vitest'
import { adminReturnTo, authDestination } from './auth-navigation'

it('preserves the full original route through both standalone auth pages', () => {
  const location = { pathname: '/users', search: '?new=1', hash: '#invite' }
  for (const route of ['/login', '/password'] as const) {
    const target = new URL(authDestination(route, location), 'https://admin.example')
    expect(adminReturnTo(target.search)).toBe('/users?new=1#invite')
  }
})

it.each(['//example.com', '/\\example.com', '/.//example.com', '/%6Cogin?returnTo=/users', '/password/', '/%'])(
  'uses the Admin overview for an invalid or auth-only destination %s',
  (target) => expect(adminReturnTo(`?${new URLSearchParams({ returnTo: target })}`)).toBe('/overview'),
)
