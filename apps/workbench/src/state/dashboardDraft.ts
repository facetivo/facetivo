import type { DashboardBody } from '@console/types'
import { isDashboardBody, parseDashboardBody, isPanelForm, type PanelForm } from '../pages/dashboards/model/dashboard'

export interface DashboardDraft {
  name: string
  description: string
  body: DashboardBody
  baseVersion: number
  revision: number
}

export interface PanelDraft {
  form: PanelForm
  link: string
  baseVersion?: number
  source?: { mode: 'choose' | 'dataset' | 'sql'; sql: string; dataset: string; domainId?: string }
}

const planned = new Map<string, DashboardDraft>()
const panels = new Map<string, PanelDraft>()
let reader = ''
const keyOf = (home: string, id: string) => `facetivo.dashboard.draft:${reader}:${home}:${id}`

function read(key: string): unknown {
  try {
    const raw = sessionStorage.getItem(key)
    return raw ? JSON.parse(raw) : null
  } catch { return null }
}

function persist(key: string, value: unknown) {
  try {
    if (value === null) sessionStorage.removeItem(key)
    else sessionStorage.setItem(key, JSON.stringify(value))
  } catch { /* Keep the in-memory draft when storage is unavailable. */ }
}

export const dashboardDrafts = {
  setReader(id: string): void {
    if (id === reader) return
    reader = id
    planned.clear()
    panels.clear()
  },
  get(home: string, id: string): DashboardDraft | null {
    const key = keyOf(home, id)
    const cached = planned.get(key)
    if (cached) return cached
    const value = read(key)
    if (typeof value !== 'object' || value === null || Array.isArray(value)) return null
    const draft = value as Record<string, unknown>
    if (typeof draft.name !== 'string' || typeof draft.description !== 'string' || !isDashboardBody(draft.body) ||
      typeof draft.baseVersion !== 'number' || !Number.isInteger(draft.baseVersion) || draft.baseVersion < 1 ||
      typeof draft.revision !== 'number' || !Number.isInteger(draft.revision) || draft.revision < 1) return null
    const loaded = { name: draft.name, description: draft.description, body: parseDashboardBody(draft.body),
      baseVersion: draft.baseVersion, revision: draft.revision }
    planned.set(key, loaded)
    return loaded
  },

  set(home: string, id: string, draft: Omit<DashboardDraft, 'revision'>): DashboardDraft {
    const key = keyOf(home, id)
    const next = { ...draft, revision: (this.get(home, id)?.revision ?? 0) + 1 }
    planned.set(key, next)
    persist(key, next)
    return next
  },

  /** A successful save clears only the sent revision; edits made while saving remain drafts. */
  saved(home: string, id: string, revision: number, version: number): boolean {
    const current = this.get(home, id)
    if (!current || current.revision === revision) {
      this.clear(home, id)
      return true
    }
    const next = { ...current, baseVersion: version }
    const key = keyOf(home, id)
    planned.set(key, next)
    persist(key, next)
    return false
  },

  clear(home: string, id: string): void {
    const key = keyOf(home, id)
    planned.delete(key)
    persist(key, null)
  },

  getPanel(home: string, id: string, panelId: string): PanelDraft | null {
    const key = `${keyOf(home, id)}:panel:${panelId}`
    const cached = panels.get(key)
    if (cached) return cached
    const value = read(key)
    if (typeof value !== 'object' || value === null || Array.isArray(value)) return null
    const draft = value as Record<string, unknown>
    if (!isPanelForm(draft.form) || typeof draft.link !== 'string') return null
    let source: PanelDraft['source']
    if (draft.source !== undefined) {
      if (typeof draft.source !== 'object' || draft.source === null || Array.isArray(draft.source)) return null
      const raw = draft.source as Record<string, unknown>
      if ((raw.mode !== 'choose' && raw.mode !== 'dataset' && raw.mode !== 'sql') || typeof raw.sql !== 'string' || typeof raw.dataset !== 'string') return null
      source = { mode: raw.mode, sql: raw.sql, dataset: raw.dataset,
        ...(typeof raw.domainId === 'string' ? { domainId: raw.domainId } : {}) }
    }
    if (draft.baseVersion !== undefined && (typeof draft.baseVersion !== 'number' || !Number.isInteger(draft.baseVersion) || draft.baseVersion < 1)) return null
    const loaded = { form: draft.form, link: draft.link,
      ...(typeof draft.baseVersion === 'number' ? { baseVersion: draft.baseVersion } : {}), ...(source ? { source } : {}) }
    panels.set(key, loaded)
    return loaded
  },

  setPanel(home: string, id: string, panelId: string, draft: PanelDraft): void {
    const key = `${keyOf(home, id)}:panel:${panelId}`
    panels.set(key, draft)
    persist(key, draft)
  },

  clearPanel(home: string, id: string, panelId: string): void {
    const key = `${keyOf(home, id)}:panel:${panelId}`
    panels.delete(key)
    persist(key, null)
  },
}
