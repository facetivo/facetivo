const HOME = '/overview'

export function adminReturnTo(search: string) {
  const target = new URLSearchParams(search).get('returnTo')
  if (!target?.startsWith('/') || target.startsWith('//') || target.includes('\\') || /[\t\r\n]/.test(target)) return HOME
  try {
    const url = new URL(target, 'https://admin.invalid')
    const path = decodeURIComponent(url.pathname).replace(/\/+$/, '').toLowerCase()
    if (url.origin === 'https://admin.invalid' && !path.startsWith('//') && path !== '/login' && path !== '/password') return target
  } catch {
    return HOME
  }
  return HOME
}

export function authDestination(route: '/login' | '/password', location: { pathname: string; search: string; hash: string }) {
  return `${route}?${new URLSearchParams({ returnTo: location.pathname + location.search + location.hash })}`
}
