// Consent for running a page as written, bound to the page it was given to.
//
// A slug is not enough: a page keeps its address while its body changes, and the body is the code.
// The one thing worth remembering is "this exact text was allowed", so what is stored is a digest of
// the body — same slug, same bytes, no question; anything else, ask again.
//
// The digest itself is not computed here: the server writes it in the same statement that writes the
// body, so there is one way to produce the pair and no way for them to disagree. This module only
// remembers the answer.

const key = (account: string, id: string) =>
  `facetivo.docRun.${encodeURIComponent(account)}.${encodeURIComponent(id)}`

// A page has more than one body in play — what was published, what is being drafted — and the
// reader may have allowed both. Keeping a short list rather than the last one means discarding a
// draft goes back to a page that is already allowed, instead of asking about a body nobody changed.
const LIMIT = 8

/** Every digest of this page that has been allowed in this session. */
export function allowedBy(account: string, id: string): string[] {
  try {
    const stored = sessionStorage.getItem(key(account, id))
    return stored ? stored.split(',').filter(Boolean) : []
  } catch {
    return []
  }
}

export function allow(account: string, id: string, digest: string): void {
  if (!account || !digest) return
  try {
    const kept = allowedBy(account, id).filter((seen) => seen !== digest)
    kept.push(digest)
    sessionStorage.setItem(key(account, id), kept.slice(-LIMIT).join(','))
  } catch {
    // A browser that refuses storage simply asks again; nothing here is a source of truth.
  }
}

export function revokeAllowed(account: string, id: string): void {
  try {
    sessionStorage.removeItem(key(account, id))
  } catch {
    // If the browser refuses storage, the next read will ask again.
  }
}

// Saying no is remembered for the body it was said about. Without that, the dialog would reopen on
// the next render of the same page — and a page that was declined is not a page to keep asking
// about. A body that changed is a new question, so the digest is what is stored.
const declinedKey = (account: string, id: string) =>
  `facetivo.docDeclined.${encodeURIComponent(account)}.${encodeURIComponent(id)}`

export function declinedBody(account: string, id: string): string {
  try {
    return sessionStorage.getItem(declinedKey(account, id)) ?? ''
  } catch {
    return ''
  }
}

export function declineBody(account: string, id: string, digest: string): void {
  if (!account) return
  try {
    sessionStorage.setItem(declinedKey(account, id), digest)
  } catch {
    // Nothing to remember with; the dialog comes back, which is not harmful.
  }
}
