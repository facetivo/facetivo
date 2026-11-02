// Consent for running a page as written, bound to the page it was given to.
//
// A slug is not enough: a page keeps its address while its body changes, and the body is the code.
// The one thing worth remembering is "this exact text was allowed", so what is stored is a digest of
// the body — same slug, same bytes, no question; anything else, ask again.
//
// The digest itself is not computed here: the server writes it in the same statement that writes the
// body, so there is one way to produce the pair and no way for them to disagree. This module only
// remembers the answer.

const key = (slug: string) => `facetivo.docRun.${slug}`

// A page has more than one body in play — what was published, what is being drafted — and the
// reader may have allowed both. Keeping a short list rather than the last one means discarding a
// draft goes back to a page that is already allowed, instead of asking about a body nobody changed.
const LIMIT = 8

/** Every digest of this page that has been allowed in this session. */
export function allowedBy(slug: string): string[] {
  try {
    const stored = sessionStorage.getItem(key(slug))
    return stored ? stored.split(',').filter(Boolean) : []
  } catch {
    return []
  }
}

export function allow(slug: string, digest: string): void {
  if (!digest) return
  try {
    const kept = allowedBy(slug).filter((seen) => seen !== digest)
    kept.push(digest)
    sessionStorage.setItem(key(slug), kept.slice(-LIMIT).join(','))
  } catch {
    // A browser that refuses storage simply asks again; nothing here is a source of truth.
  }
}

// Saying no is remembered for the body it was said about. Without that, the dialog would reopen on
// the next render of the same page — and a page that was declined is not a page to keep asking
// about. A body that changed is a new question, so the digest is what is stored.
const declinedKey = (slug: string) => `facetivo.docDeclined.${slug}`

export function declinedBody(slug: string): string {
  try {
    return sessionStorage.getItem(declinedKey(slug)) ?? ''
  } catch {
    return ''
  }
}

export function declineBody(slug: string, digest: string): void {
  try {
    sessionStorage.setItem(declinedKey(slug), digest)
  } catch {
    // Nothing to remember with; the dialog comes back, which is not harmful.
  }
}
