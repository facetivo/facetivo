export const mcpConsentPage = '/s/me/mcp/authorize'
const pendingConsent = 'facetivo.mcpConsent'

export function rememberMCPConsent(search: string) {
  const next = new URLSearchParams(search).get('returnTo')
  if (next?.startsWith(mcpConsentPage + '?')) {
    try { window.sessionStorage.setItem(pendingConsent, next) } catch { /* The OAuth client can reopen authorization. */ }
  }
}

export function takeMCPConsent(): string | undefined {
  try {
    const next = window.sessionStorage.getItem(pendingConsent)
    if (next === null) return
    window.sessionStorage.removeItem(pendingConsent)
    if (next.startsWith(mcpConsentPage + '?')) return next
  } catch { /* The OAuth client can reopen authorization. */ }
}
