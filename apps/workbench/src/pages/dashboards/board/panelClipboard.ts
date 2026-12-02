import type { DashboardPanel } from '@console/types'
import { parseDashboardBody } from '../model/dashboard'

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
    if (!value || typeof value !== 'object') return null
    // A section belongs to one board; a copied panel crosses boards ungrouped, so the clipboard
    // checks it as such rather than rejecting a panel whose section is not in this board.
    const portable = { ...(value as Record<string, unknown>), section: undefined }
    const body = parseDashboardBody({ panels: [portable], filterRows: [], links: [] })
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
    // Pasting is cross-board; the target has no section with the source id. A duplicate on the
    // same board passes a suffix and keeps its section.
    section: suffix === undefined ? undefined : source.section,
    ...(title ? { title } : {}),
  }
}
