import type { DashboardPanel } from '@console/types'
import { repack } from './dashboard'

export interface GridSize {
  columns: number
  rowHeight: number
  gap: number
}

/** Geometry only. Fit content into whole grid rows, then remove the holes left by shorter cards. */
export function contentLayout(panels: DashboardPanel[], heights: Record<string, number>, grid: GridSize): DashboardPanel[] {
  const fitted = panels.map((panel) => {
    const height = heights[panel.id]
    if (panel.viz.heightMode === 'fixed' || height === undefined) return panel
    const h = Math.max(1, Math.ceil((height + grid.gap) / (grid.rowHeight + grid.gap)))
    return h === panel.h ? panel : { ...panel, h }
  })
  return repack(fitted, grid.columns)
}
