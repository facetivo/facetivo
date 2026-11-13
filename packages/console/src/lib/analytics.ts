import { newID } from './id'

/**
 * What the browser reports about itself: which page is open, for how long, what was pressed.
 *
 * Only what the server cannot see — a question asked or a statement run is already a record. Nothing
 * here carries text a person typed, and a batch that cannot be delivered is dropped rather than
 * retried: a page that lags to report a view is a page that got worse.
 */

type Props = Record<string, string | number | boolean>

/**
 * The affordances worth a row. Closed, so a typo is a compile error rather than a second spelling of
 * one action; the server holds the same list and drops what it does not know.
 */
export type UiTarget =
  | 'chat.send' | 'chat.stop' | 'chat.artifact.open'
  | 'dataset.create' | 'dataset.update' | 'dataset.delete'
  | 'dataset.preview' | 'dataset.relation.add' | 'dataset.relation.remove'
  | 'dashboard.create' | 'dashboard.delete'
  | 'dashboard.filter.add' | 'dashboard.filter.remove'
  | 'panel.create' | 'panel.update' | 'panel.edit' | 'panel.remove'
  | 'document.create' | 'document.delete'
  | 'agent.create' | 'agent.update' | 'agent.run'
  | 'connector.create' | 'connector.delete' | 'connector.createAgent'
  | 'space.create' | 'member.invite'

interface QueuedEvent {
  name: string
  entity: string
  entityId: string
  occurredAt: string
  props: Props
}

/**
 * What is on screen, in the product's own words.
 *
 * Not the URL: a path is the router's shape of the day, and counting by it makes a route rename look
 * like a change in behaviour. `/s/me/c/abc` is "a conversation, abc" whoever routes it.
 */
interface Entity {
  entity: string
  entityId: string
}

// The sections of the shell, named for the thing they show. A section missing here is reported as
// `other` — a bug worth seeing rather than a string nobody queries by.
const SECTIONS: Record<string, string> = {
  c: 'conversation',
  doc: 'document',
  docs: 'document_list',
  datasets: 'dataset',
  dashboard: 'dashboard',
  agents: 'agent',
  connectors: 'connector',
  members: 'member',
  presets: 'preset',
  history: 'history',
  settings: 'settings',
}

/** Reads a path into the entity it shows: the section, and the id when the path names one. */
function describe(path: string): Entity {
  const parts = path.split(/[?#]/)[0].split('/').filter(Boolean)
  // `/s/:space` is a new conversation; `/s/:space/:section/:id?` is a section and one of it.
  if (parts[0] !== 's' || parts.length < 2) return { entity: 'other', entityId: '' }
  if (parts.length === 2) return { entity: 'conversation', entityId: '' }
  const entity = SECTIONS[parts[2]] ?? 'other'
  return { entity, entityId: parts[3] ? decodeURIComponent(parts[3]) : '' }
}

const ENDPOINT = '/api/events'
const BATCH = 20
// A close that gets no chance to run costs one interval, not the whole visit.
// Half an hour on one page is a tab left open, not reading.
const DWELL_CAP_MS = 30 * 60_000

let queue: QueuedEvent[] = []
let sessionId = ''
let starting: Promise<string> | null = null
let current: Entity = { entity: '', entityId: '' }
let visibleSince = 0

/**
 * The name of this visit, from the server that writes its first row.
 *
 * Asked for once per tab, before anything is reported, and kept in `sessionStorage` so a reload stays
 * the same visit. If the server cannot be reached the visit still counts under a local name: losing
 * the name is worse than losing the distinction between one page load and the next.
 */
function ensureSession(): Promise<string> {
  if (sessionId) return Promise.resolve(sessionId)
  if (starting) return starting
  let kept = ''
  try {
    kept = sessionStorage.getItem('facetivo.session') ?? ''
  } catch {
    // Storage off: the visit does not survive a reload, which is all it loses.
  }
  if (kept) {
    sessionId = kept
    return Promise.resolve(kept)
  }
  starting = fetch('/api/analytics/session', {
    method: 'POST',
    credentials: 'same-origin',
  })
    .then((response) => (response.ok ? response.json() : Promise.reject(new Error('no session'))))
    .then((body: { sessionId?: string }) => {
      sessionId = body.sessionId || newID()
      try {
        sessionStorage.setItem('facetivo.session', sessionId)
      } catch {
        // Storage off, as above.
      }
      return sessionId
    })
    .catch(() => {
      sessionId = newID()
      return sessionId
    })
    .finally(() => { starting = null })
  return starting
}

/**
 * One press of a named affordance. The name is the whole payload the table counts; anything else in
 * `props` is a small closed value, never text somebody typed.
 */
export function press(target: UiTarget, props: Props = {}): void {
  track('ui.click', { target, ...props })
}

/** One event, queued. */
export function track(name: string, props: Props = {}): void {
  // Reporting is not allowed to break the page it reports on: a visitor whose browser refuses any of
  // this still gets a working product, and loses a row nobody will miss.
  try {
    if (!current.entity) return
    queue.push({
      name,
      entity: current.entity,
      entityId: current.entityId,
      occurredAt: new Date().toISOString(),
      props,
    })
    if (queue.length >= BATCH) void flush()
  } catch {
    // Nothing here is worth an exception in the product's own event path.
  }
}

/** Sends what is queued, with `keepalive` so the request survives the page going away. */
export async function flush(): Promise<void> {
  if (queue.length === 0) return
  const batch = queue
  queue = []
  // The name comes first: an event without a visit is a row nobody can put in a trail.
  const sessionId = await ensureSession()
  await fetch(ENDPOINT, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ events: batch.map((one) => ({ ...one, sessionId })) }),
    credentials: 'same-origin',
    keepalive: true,
  }).catch(() => undefined)
}

/** How much of the current page has been read: visible time only, capped. */
function dwell(): number {
  if (!visibleSince) return 0
  return Math.min(DWELL_CAP_MS, Math.max(0, performance.now() - visibleSince))
}

/** Starts reporting; the returned function stops it. Mounted once, inside the authenticated shell. */
export function installPageTracking(): () => void {
  void ensureSession()

  const leave = () => {
    if (!current.entity) return
    const visible = Math.round(dwell())
    // A leave with nothing to say is a leave nobody reads.
    if (visible > 0) track('page.leave', { visibleMs: visible, capped: visible >= DWELL_CAP_MS })
    visibleSince = 0
  }

  const onHide = () => {
    if (document.visibilityState === 'hidden') {
      leave()
      void flush()
    } else {
      // Back from a background tab: the time away was not reading.
      visibleSince = performance.now()
    }
  }

  const onLeave = () => {
    leave()
    void flush()
  }

  // The first page is the shell's to announce, through `pageChanged`.
  document.addEventListener('visibilitychange', onHide)
  window.addEventListener('pagehide', onLeave)

  return () => {
    document.removeEventListener('visibilitychange', onHide)
    window.removeEventListener('pagehide', onLeave)
    leave()
    void flush()
  }
}

/** Called by the shell when the route changes: the page that was open is closed, the next is opened. */
export function pageChanged(path: string): void {
  // Only the leaving half needs a page to leave: the first call is the one that has one to open.
  if (current.entity) {
    const visible = Math.round(dwell())
    if (visible > 0) track('page.leave', { visibleMs: visible, capped: visible >= DWELL_CAP_MS })
  }
  current = describe(path)
  visibleSince = performance.now()
  track('page.view')
  // The dwell of the page just left is known: send it now, in case nothing fires `pagehide`.
  void flush()
}
