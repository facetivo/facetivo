// Whether a page runs, and whether the reader has to be asked first.
//
// The rule is small enough to sit in a comment but not small enough to leave inlined in a component
// that also draws a document: five sources of a "yes" — this document at this text is trusted, this
// writer is, this place is, this body was allowed for the session, or its author is writing it right
// now — and one of a "no", a decline remembered against this body. Written out, it is a table
// somebody can check without rendering anything.
export interface RunQuestion {
  /** Something in the body needs a frame: code, a style, a handler. */
  wantsFrame: boolean
  /** The author is editing here, so what is on screen is theirs to run. */
  authoring: boolean
  /** This document, at this text, is trusted. */
  trustedDocument: boolean
  /** The person who wrote this document is trusted: their documents run wherever they live. */
  trustedWriter: boolean
  /** The place this page lives in is trusted: whosever pages are there run. */
  trustedSpace: boolean
  /** Digests allowed in this session. */
  allowed: string[]
  /** Digest of the body on screen; empty when the server has not written one yet. */
  digest: string
  /** The digest this reader declined, or empty. */
  declined: string
  /** The reader asked again after declining. */
  askAgain: boolean
}

/** What let a document run — the row that offers to take it back needs to know what to take back. */
export type RunReason = 'authoring' | 'document' | 'writer' | 'space' | 'digest' | null

export interface RunDecision {
  running: boolean
  /** The dialog is open: somebody has to answer before anything runs. */
  ask: boolean
  /** The notice row: the way back for a reader who declined. */
  offer: boolean
  reason: RunReason
}

export function decideRun(question: RunQuestion): RunDecision {
  const {
    wantsFrame,
    authoring,
    trustedDocument,
    trustedWriter,
    trustedSpace,
    allowed,
    digest,
    declined,
    askAgain,
  } = question
  if (!wantsFrame) return { running: false, ask: false, offer: false, reason: null }
  const consented = digest !== '' && allowed.includes(digest)
  // Ordered by how local the reason is: what the author is typing beats a standing answer about
  // them, which beats a standing answer about the place.
  const reason: RunReason = authoring
    ? 'authoring'
    : trustedDocument
      ? 'document'
      : trustedWriter
        ? 'writer'
        : trustedSpace
          ? 'space'
          : consented
            ? 'digest'
            : null
  const running = reason !== null
  // Nothing to ask about before the server has written a digest: a question with no body behind it
  // would be answered about nothing, and the digest is what the answer is remembered against.
  const ask = !running && digest !== '' && (askAgain || declined !== digest)
  return { running, ask, offer: !running && !ask, reason }
}
