import type { DashboardBody } from '@console/types'
import { isDashboardBody, parseDashboardBody, isPanelForm, type PanelForm } from '../pages/dashboards/model/dashboard'

export interface DashboardDraft {
  name: string
  description: string
  body: DashboardBody
  baseVersion: number
  draftVersion?: number
  revision: number
}

export interface PanelDraft {
  form: PanelForm
  baseVersion?: number
  draftVersion?: number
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
      !isVersion(draft.baseVersion) || (draft.draftVersion !== undefined && !isVersion(draft.draftVersion)) ||
      typeof draft.revision !== 'number' || !Number.isInteger(draft.revision) || draft.revision < 1) return null
    const loaded = { name: draft.name, description: draft.description, body: parseDashboardBody(draft.body),
      baseVersion: draft.baseVersion, draftVersion: draft.draftVersion as number | undefined, revision: draft.revision }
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
  saved(home: string, id: string, revision: number, version: number, draftVersion?: number): boolean {
    const current = this.get(home, id)
    if (!current || current.revision === revision) {
      this.clear(home, id)
      return true
    }
    const next = { ...current, baseVersion: version, draftVersion }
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

  discard(home: string, id: string): void {
    this.clear(home, id)
    const prefix = `${keyOf(home, id)}:panel:`
    for (const key of panels.keys()) if (key.startsWith(prefix)) panels.delete(key)
    try {
      for (let index = sessionStorage.length - 1; index >= 0; index--) {
        const key = sessionStorage.key(index)
        if (key?.startsWith(prefix)) sessionStorage.removeItem(key)
      }
    } catch { /* In-memory drafts have already been discarded. */ }
  },

  getPanel(home: string, id: string, panelId: string): PanelDraft | null {
    const key = `${keyOf(home, id)}:panel:${panelId}`
    const cached = panels.get(key)
    if (cached) return cached
    const value = read(key)
    if (typeof value !== 'object' || value === null || Array.isArray(value)) return null
    const draft = value as Record<string, unknown>
    if (!isPanelForm(draft.form)) return null
    if (draft.baseVersion !== undefined && !isVersion(draft.baseVersion) ||
        draft.draftVersion !== undefined && !isVersion(draft.draftVersion)) return null
    // Older drafts kept a translated title separately until the single title input was edited.
    const { storedTitle, ...form } = draft.form as PanelForm & { storedTitle?: unknown }
    if (form.title === '' && storedTitle && typeof storedTitle === 'object' && !Array.isArray(storedTitle) &&
      Object.values(storedTitle).every((title) => typeof title === 'string')) form.title = storedTitle as Record<string, string>
    const loaded = { form, ...(typeof draft.baseVersion === 'number' ? { baseVersion: draft.baseVersion } : {}),
      ...(typeof draft.draftVersion === 'number' ? { draftVersion: draft.draftVersion } : {}) }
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

function isVersion(value: unknown): value is number {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0
}
