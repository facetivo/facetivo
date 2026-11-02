import type { DashboardBody } from '@console/types'

/**
 * A dashboard being edited, kept across routes.
 *
 * A panel is edited on its own page and the result is a change to the dashboard, not to the store: the
 * reader comes back, looks at the whole thing, and then decides. That needs the change to survive the
 * trip, which a component's own state does not — leaving the page unmounts it.
 *
 * It is deliberately not durable: closing the tab forgets the draft, the same as closing the editor
 * before deciding. What is saved lives in the database, and only the dashboard's Save puts it there.
 */
interface Planned {
  body: DashboardBody
  /** When it was put here, so a stale plan is not mistaken for a fresh one. */
  at: number
}

const planned = new Map<string, Planned>()

export const dashboardDrafts = {
  get(id: string): DashboardBody | null {
    return planned.get(id)?.body ?? null
  },

  set(id: string, body: DashboardBody): void {
    planned.set(id, { body, at: Date.now() })
  },

  clear(id: string): void {
    planned.delete(id)
  },
}
