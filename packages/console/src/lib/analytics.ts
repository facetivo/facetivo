import { WORKBENCH_API } from './apiPaths'
import { newID } from './id'
import type { Page, UiTarget } from './analyticsCatalog'

export type { UiTarget } from './analyticsCatalog'

interface Screen {
  entity: Page
  entityId: string
}

const uuid = /^[a-f\d]{8}-(?:[a-f\d]{4}-){3}[a-f\d]{12}$/i

// Only persistent resource IDs and explicit modes survive routing. Filter values,
// dataset slugs, editor contents and arbitrary path components never leave the tab.
export function describePage(path: string, search = ''): Screen {
  const [root, space, section, id, child, detail] = path.split(/[?#]/)[0].split('/').filter(Boolean)
  const screen = (entity: Page, key?: string) => ({ entity, entityId: key && uuid.test(key) ? key : '' })
  if (root !== 's' || !space) return screen('other')
  const params = new URLSearchParams(search)
  switch (section) {
    case undefined: return screen('conversation_new')
    case 'c': return screen('conversation', id)
    case 'history': return screen('history')
    case 'doc': return screen(!id ? 'document_list' : params.get('edit') === '1' ? 'document_edit' : 'document', id)
    case 'docs': return screen('document_list')
    case 'datasets': return screen(!id ? 'dataset_list' : id === 'sql' ? 'dataset_sql' : 'dataset', id)
    case 'dashboard': {
      if (!id) return screen('dashboard_list')
      if (child === 'explore') return screen(detail === 'prometheus' ? 'prometheus_editor' : 'panel_editor', id)
      const mode = params.get('dashboardMode')
      return screen(mode === 'edit' ? 'dashboard_edit' : mode === 'preview' ? 'dashboard_preview' : 'dashboard', id)
    }
    case 'integrations': return screen(id === 'triggers' ? 'trigger' : id === 'runs' ? 'integration_run' : 'connector', child)
    case 'connectors': return screen('connector', id)
    case 'agents': return screen(id ? 'agent' : 'agent_list', id)
    case 'a': return screen('agent_entry', id)
    case 'members': return screen('member')
    case 'settings': return screen('settings')
    case 'external-tools': return screen('external_tool', id)
    case 'handbook': return screen('handbook', id)
    case 'presets': return screen('preset')
    case 'help': return screen('help')
    default: return screen('other')
  }
}

type Click = { target: UiTarget; format?: 'html' | 'markdown' }
type Event = Screen & {
  name: 'page.view' | 'page.leave' | 'page.stay' | 'ui.click'
  occurredAt: string
  props: { viewId: string } & (Click | { visibleMs?: number; capped?: boolean })
}

const CAP = 30 * 60_000
const STORAGE = 'facetivo.visit'
const BATCH = 20

// Keep a visit across reloads but never across account changes or long absences.
function visit(actor: string, fresh = false) {
  let id = ''
  try {
    const saved = JSON.parse(sessionStorage.getItem(STORAGE) ?? 'null')
    if (!fresh && saved?.actor === actor && saved.at > Date.now() - CAP && saved.at <= Date.now() && typeof saved.id === 'string') id = saved.id
  } catch { /* Private browsing can disable storage. */ }
  const started = id ? Promise.resolve(id) : fetch(`${WORKBENCH_API}/analytics/session`, {
    method: 'POST', credentials: 'same-origin', keepalive: true,
  }).then(async response => response.ok && (await response.json()).sessionId)
    .catch(() => '').then((value: string) => value || newID())
  let pending: Promise<unknown> = started
  const send = (events: Event[]) => {
    // Serialize batches. The database sequence is also the order of steps within a visit.
    pending = pending.then(async () => {
      const sessionId = await started
      // Do not attribute a delayed batch to a different signed-in account.
      if (tracker && tracker.actor !== actor) return
      try {
        if (tracker?.currentVisit() === send) sessionStorage.setItem(STORAGE, JSON.stringify({ actor, id: sessionId, at: Date.now() }))
      } catch { /* A reload will start another visit. */ }
      await fetch(`${WORKBENCH_API}/events`, {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        credentials: 'same-origin', keepalive: true,
        body: JSON.stringify({ events: events.map(event => ({ ...event, sessionId })) }),
      })
    }).catch(() => undefined)
  }
  return send
}

function createTracker(actor: string) {
  let send = visit(actor)
  const queue: Event[] = []
  let page: Screen | undefined
  let route = ''
  let viewId = ''
  let since: number | undefined
  let hiddenAt: number | undefined
  let visibleMs = 0
  let reported = 0
  const flush = () => {
    if (queue.length) send(queue.splice(0))
  }
  const emit = (name: Event['name'], props: Click | { visibleMs?: number; capped?: boolean } = {}) => {
    if (!page || !viewId) return
    queue.push({ ...page, name, occurredAt: new Date().toISOString(), props: { viewId, ...props } })
    if (queue.length >= BATCH) flush()
  }
  const checkpoint = (finish = false) => {
    if (since !== undefined) {
      const now = performance.now()
      visibleMs = Math.min(CAP, visibleMs + Math.max(0, now - since))
      since = now
    }
    // Cumulative checkpoints make hidden tabs, repeated pagehide and lost closes idempotent.
    const duration = Math.round(visibleMs)
    if (duration > 0 && (finish || duration > reported)) {
      emit(finish ? 'page.leave' : 'page.stay', { visibleMs: duration, capped: duration >= CAP })
      reported = duration
    }
    if (finish) {
      since = undefined
      viewId = ''
      visibleMs = reported = 0
    }
  }
  const resume = () => {
    if (!page || document.hidden || since !== undefined) return
    if (hiddenAt !== undefined && Date.now() - hiddenAt >= CAP) {
      checkpoint(true)
      flush()
      send = visit(actor, true)
    }
    hiddenAt = undefined
    since = performance.now()
    if (!viewId) {
      viewId = newID()
      emit('page.view')
      flush()
    }
  }
  const visibility = () => {
    if (!document.hidden) return resume()
    hiddenAt ??= Date.now()
    checkpoint()
    since = undefined
    flush()
  }
  const close = () => {
    hiddenAt ??= Date.now()
    checkpoint(true)
    flush()
  }
  const timer = window.setInterval(flush, 5000)
  const heartbeat = window.setInterval(() => {
    if (since !== undefined && reported < CAP) { checkpoint(); flush() }
  }, 30_000)
  document.addEventListener('visibilitychange', visibility)
  window.addEventListener('pagehide', close)
  window.addEventListener('pageshow', resume)
  return {
    actor,
    currentVisit: () => send,
    change(path: string, search: string) {
      const next = describePage(path, search)
      // Workspace switches and different boards count. Changing a filter or a run ID does not.
      if (route === path && page?.entity === next.entity) return
      checkpoint(true)
      route = path
      page = next
      resume()
      flush()
    },
    click(props: Click) {
      if (since !== undefined) emit('ui.click', props)
    },
    dispose() {
      window.clearInterval(timer)
      window.clearInterval(heartbeat)
      document.removeEventListener('visibilitychange', visibility)
      window.removeEventListener('pagehide', close)
      window.removeEventListener('pageshow', resume)
      close()
      try { sessionStorage.removeItem(STORAGE) } catch { /* Storage unavailable. */ }
    },
  }
}

let tracker: ReturnType<typeof createTracker> | undefined
let generation = 0

export function installPageTracking(actor: string): () => void {
  const mounted = ++generation
  if (tracker?.actor !== actor) {
    tracker?.dispose()
    tracker = createTracker(actor)
  }
  // React's effect replay mounts the same authenticated shell again in this task.
  return () => queueMicrotask(() => {
    if (mounted !== generation) return
    tracker?.dispose()
    tracker = undefined
  })
}

export function pageChanged(path: string, search = ''): void {
  tracker?.change(path, search)
}

export function press(target: UiTarget, props?: Pick<Click, 'format'>): void {
  tracker?.click({ target, format: props?.format })
}
