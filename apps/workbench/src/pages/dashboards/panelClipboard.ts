import type { DashboardPanel } from '@console/types'
import { parseDashboardBody } from './dashboard'

const KEY = 'facetivo.panel.clipboard'
const VERSION = 1

interface StoredPanel {
  version: number
  panel: unknown
}

function newPanelID(): string {
  return Math.random().toString(36).slice(2, 10)
}

function deepPanel(panel: DashboardPanel): DashboardPanel {
  return JSON.parse(JSON.stringify(panel)) as DashboardPanel
}

/** A panel from an untrusted store is not a panel until the same checks a saved board goes through
 *  accept it. A stale or hand-edited clipboard must not be able to reach the renderer. */
function validPanel(value: unknown): DashboardPanel | null {
  try {
    const body = parseDashboardBody({ panels: [value], filterRows: [], links: [] })
    return body.panels[0] ?? null
  } catch {
    return null
  }
}

export function readPanelClipboard(): DashboardPanel | null {
  try {
    if (typeof localStorage === 'undefined') return null
    const raw = localStorage.getItem(KEY)
    if (!raw) return null
    const stored = JSON.parse(raw) as Partial<StoredPanel>
    if (stored.version !== VERSION) return null
    return validPanel(stored.panel)
  } catch {
    return null
  }
}

/** Keep a validated copy; the caller still gets the panel it just copied even when storage is
 *  unavailable, because the in-memory state is the part that matters for this tab. */
export function writePanelClipboard(panel: DashboardPanel): DashboardPanel | null {
  const clean = validPanel(panel)
  if (!clean) return null
  try {
    localStorage.setItem(KEY, JSON.stringify({ version: VERSION, panel: clean } satisfies StoredPanel))
  } catch {
    /* The in-memory copy still works when storage is unavailable. */
  }
  return clean
}

export function clonePanelForBoard(
  panel: DashboardPanel,
  y: number,
  suffix?: string,
): DashboardPanel {
  const source = deepPanel(panel)
  const title =
    suffix === undefined
      ? source.title
      : source.title === undefined
        ? undefined
        : typeof source.title === 'string'
          ? `${source.title} ${suffix}`
          : Object.fromEntries(Object.entries(source.title).map(([language, text]) => [language, `${text} ${suffix}`]))
  return {
    ...source,
    id: newPanelID(),
    y,
    ...(title ? { title } : {}),
  }
}
