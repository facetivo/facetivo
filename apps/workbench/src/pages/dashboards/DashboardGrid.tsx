import { useLayoutEffect, useMemo, useRef, useState, type PointerEvent as ReactPointerEvent, type ReactNode } from 'react'
import { useI18n } from '@console/i18n'
import { CloseIcon, MaximizeIcon, PencilIcon, RefreshIcon } from '@console/components/icons'
import type { DashboardPanel } from '@console/types'
import type { ChartChrome } from '../../chart-spec/ChartCard'
import { pickText } from '../../chart-spec/text'
import { GRID, clampPlacement, settle } from './dashboard'
import { contentLayout } from './layout'

/** Content height and gestures share one layout; measurements never change an answer. */
interface Drag {
  id: string
  mode: 'move' | 'resize'
  pointerX: number
  pointerY: number
  origin: DashboardPanel
  placements: DashboardPanel[]
  columnWidth: number
  rowStep: number
}

export function DashboardGrid({
  panels,
  grid = GRID,
  editable,
  onPlace,
  onOpen,
  onRemove,
  renderPanel,
  onLayout,
}: {
  panels: DashboardPanel[]
  grid?: { columns: number; rowHeight: number; gap: number }
  editable: boolean
  onLayout?: (panels: DashboardPanel[]) => void
  onPlace: (panel: DashboardPanel) => void
  onOpen: (panel: DashboardPanel) => void
  onRemove: (panel: DashboardPanel) => void
  /**
   * The body, and a way for it to hand back what it knows: how many rows, how long it took, and
   * what to do about it. Those belong in the header, which is this component's row.
   */
  renderPanel: (panel: DashboardPanel, report: (chrome: ChartChrome | null) => void) => ReactNode
}) {
  const { t, locale } = useI18n()
  const gridRef = useRef<HTMLDivElement>(null)
  const [drag, setDrag] = useState<Drag | null>(null)
  const [preview, setPreview] = useState<DashboardPanel | null>(null)
  const [chrome, setChrome] = useState<Record<string, ChartChrome | null>>({})
  const [heights, setHeights] = useState<Record<string, number>>({})
  const fitted = useMemo(() => contentLayout(panels, heights, grid), [panels, heights, grid])
  const layout = drag?.placements ?? fitted
  const shownPanels = preview ? settle(layout, preview, grid.columns) : layout
  const reportLayout = useRef(onLayout)
  reportLayout.current = onLayout
  useLayoutEffect(() => { reportLayout.current?.(layout) }, [layout])

  useLayoutEffect(() => {
    const host = gridRef.current
    if (!host || drag) return
    let frame = 0
    const measure = () => {
      if (window.matchMedia('(max-width: 720px)').matches) return
      const next: Record<string, number> = {}
      for (const card of host.querySelectorAll<HTMLElement>(".wb-dashboard-card[data-height-mode='content']")) {
        const content = card.querySelector<HTMLElement>('.wb-dashboard-card-content')!
        const header = card.querySelector<HTMLElement>('.wb-dashboard-card-head')!
        const style = getComputedStyle(card)
        next[card.dataset.panelId!] = Math.ceil(header.getBoundingClientRect().height + content.getBoundingClientRect().height +
          parseFloat(style.borderTopWidth) + parseFloat(style.borderBottomWidth))
      }
      setHeights((current) => Object.keys(next).length === Object.keys(current).length &&
        Object.entries(next).every(([key, value]) => current[key] === value) ? current : next)
    }
    const schedule = () => { cancelAnimationFrame(frame); frame = requestAnimationFrame(measure) }
    const observer = new ResizeObserver(schedule)
    for (const element of host.querySelectorAll('.wb-dashboard-card-content, .wb-dashboard-card-head')) observer.observe(element)
    schedule()
    return () => { cancelAnimationFrame(frame); observer.disconnect() }
  }, [panels, drag])

  const begin = (panel: DashboardPanel, mode: Drag['mode']) => (event: ReactPointerEvent<HTMLElement>) => {
    if (!editable || window.matchMedia('(max-width: 720px)').matches) return
    if ((event.target as HTMLElement).closest('button')) return
    const host = gridRef.current
    if (!host) return
    const style = getComputedStyle(host)
    const width = host.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight)
    event.preventDefault()
    event.currentTarget.setPointerCapture(event.pointerId)
    setDrag({
      id: panel.id,
      mode,
      pointerX: event.clientX,
      pointerY: event.clientY,
      origin: panel,
      placements: layout,
      columnWidth: (width + grid.gap) / grid.columns,
      rowStep: grid.rowHeight + grid.gap,
    })
  }

  const move = (event: ReactPointerEvent<HTMLElement>) => {
    if (!drag) return
    const across = Math.round((event.clientX - drag.pointerX) / drag.columnWidth)
    const down = Math.round((event.clientY - drag.pointerY) / drag.rowStep)
    const next =
      drag.mode === 'move'
        ? { ...drag.origin, x: drag.origin.x + across, y: drag.origin.y + down }
        : { ...drag.origin, w: drag.origin.w + across, h: drag.origin.h + down,
            viz: { ...drag.origin.viz, heightMode: 'fixed' as const } }
    setPreview(clampPlacement(next, grid.columns))
  }

  const end = () => {
    // A press that never moved is a click, and a click on a panel opens it rather than restating
    // where it already is.
    if (drag && preview) onPlace(preview)
    setDrag(null)
    setPreview(null)
  }

  return (
    <div
      ref={gridRef}
      className="wb-dashboard-grid"
      data-dragging={drag ? drag.mode : undefined}
      style={{
        gridTemplateColumns: `repeat(${grid.columns}, minmax(0, 1fr))`,
        gridAutoRows: `${grid.rowHeight}px`,
        gap: `${grid.gap}px`,
      }}
    >
      {shownPanels.map((panel) => {
        const shown = panel
        const title = pickText(panel.title, locale, panel.defaultLocale) ?? t('dashboards.untitledPanel')
        const chromeOf = chrome[panel.id]
        return (
          <section
            key={panel.id}
            className="wb-dashboard-card"
            data-active={preview?.id === panel.id ? '' : undefined}
            data-panel-id={panel.id}
            data-height-mode={panel.viz.heightMode ?? 'content'}
            style={{
              gridColumn: `${shown.x + 1} / span ${shown.w}`,
              gridRow: `${shown.y + 1} / span ${shown.h}`,
            }}
          >
            <header
              className="wb-dashboard-card-head"
              onPointerDown={begin(panel, 'move')}
              onPointerMove={move}
              onPointerUp={end}
              onPointerCancel={end}
            >
              {/* The name is text, not a button: the whole strip is the handle a card is dragged
                  by, and a button inside it turns every drag into a click on release. */}
              <span className="wb-dashboard-card-title">{title}</span>
              {/* What the answer cost and what can be done with it, on the header's own line and
                  only while the card is looked at. A dashboard of six cards with six control strips is
                  a wall of chrome; the numbers are there when a finger is on one. */}
              {chromeOf ? (
                <span className="wb-dashboard-card-meta">
                  {t('workbench.chartRowCount', { count: chromeOf.rowCount })}
                  {chromeOf.elapsedMs === undefined ? null : ` · ${chromeOf.elapsedMs} ms`}
                </span>
              ) : null}
              {chromeOf?.hasSql ? (
                <button
                  type="button"
                  className="wb-dashboard-card-act wb-dashboard-card-sql"
                  aria-expanded={chromeOf.sqlOpen}
                  onClick={chromeOf.toggleSql}
                >
                  {t('workbench.chartSql')}
                </button>
              ) : null}
              {chromeOf ? (
                <button
                  type="button"
                  className="wb-dashboard-card-act"
                  aria-label={t('workbench.chartRefresh')}
                  title={t('workbench.chartRefresh')}
                  disabled={chromeOf.refreshing}
                  onClick={chromeOf.refresh}
                >
                  <RefreshIcon size={13} />
                </button>
              ) : null}
              {editable && panel.viz.heightMode === 'fixed' ? (
                <button type="button" className="wb-dashboard-card-act"
                  aria-label={t('dashboards.fitContent')} title={t('dashboards.fitContent')}
                  onClick={() => onPlace({ ...panel, viz: { ...panel.viz, heightMode: 'content' } })}>
                  <MaximizeIcon size={13} />
                </button>
              ) : null}
              {editable ? (
                <button
                  type="button"
                  className="wb-dashboard-card-act"
                  aria-label={t('dashboards.editPanel')}
                  title={t('dashboards.editPanel')}
                  onClick={() => onOpen(panel)}
                >
                  <PencilIcon size={13} />
                </button>
              ) : null}
              {editable ? (
                <button
                  type="button"
                  className="wb-dashboard-card-act"
                  aria-label={t('dashboards.removePanel')}
                  title={t('dashboards.removePanel')}
                  onClick={() => onRemove(panel)}
                >
                  <CloseIcon size={13} />
                </button>
              ) : null}
            </header>
            <div className="wb-dashboard-card-body">
              <div className="wb-dashboard-card-content">
                {renderPanel(panel, (next) =>
                  setChrome((current) =>
                    current[panel.id] === next ? current : { ...current, [panel.id]: next },
                  ),
                )}
              </div>
            </div>
            {editable ? (
              <span
                className="wb-dashboard-card-grip"
                role="presentation"
                onPointerDown={begin(panel, 'resize')}
                onPointerMove={move}
                onPointerUp={end}
                onPointerCancel={end}
              />
            ) : null}
          </section>
        )
      })}
    </div>
  )
}
