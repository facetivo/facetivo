import { useMemo, useRef, useState, type PointerEvent as ReactPointerEvent, type ReactNode } from 'react'
import { useI18n } from '@console/i18n'
import { Menu } from '@console/components/ui'
import { CloseIcon, CopyIcon, DownloadIcon, FolderIcon, PencilIcon, RefreshIcon } from '@console/components/icons'
import type { DashboardPanel, DashboardSection } from '@console/types'
import type { ChartChrome } from '../../../chart-spec/render/ChartCard'
import { pickText } from '../../../chart-spec/model/text'
import { headerInk } from '../../../chart-spec/model/header'
import { GRID, clampPlacement, settle } from '../model/dashboard'

/**
 * The grid, and the two gestures that change it.
 *
 * A cell is measured when a gesture starts rather than tracked all the time: the arithmetic only
 * exists while somebody is holding a card, and a layout that listened to every resize would be
 * re-rendering twelve panels to move none of them.
 */
interface Drag {
  id: string
  mode: 'move' | 'resize'
  pointerX: number
  pointerY: number
  origin: DashboardPanel
  columnWidth: number
  rowStep: number
}

export function DashboardGrid({
  panels,
  grid = GRID,
  editable,
  yOffset = 0,
  sections = [],
  onPlace,
  onOpen,
  onRemove,
  onDuplicate,
  onCopy,
  onMoveToSection,
  renderPanel,
}: {
  panels: DashboardPanel[]
  grid?: { columns: number; rowHeight: number; gap: number }
  editable: boolean
  /** The first grid row drawn; a section's panels keep board coordinates but start at its own top. */
  yOffset?: number
  sections?: DashboardSection[]
  onPlace: (panel: DashboardPanel) => void
  onOpen: (panel: DashboardPanel) => void
  onRemove: (panel: DashboardPanel) => void
  onDuplicate: (panel: DashboardPanel) => void
  onCopy: (panel: DashboardPanel) => void
  onMoveToSection: (panel: DashboardPanel, sectionId: string) => void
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

  const begin = (panel: DashboardPanel, mode: Drag['mode']) => (event: ReactPointerEvent<HTMLElement>) => {
    if (!editable) return
    // A button inside the head is a command, not a grip: pressing it must not start a drag.
    if ((event.target as HTMLElement).closest('button')) return
    const host = gridRef.current
    if (!host) return
    const rect = host.getBoundingClientRect()
    event.preventDefault()
    event.currentTarget.setPointerCapture(event.pointerId)
    setDrag({
      id: panel.id,
      mode,
      pointerX: event.clientX,
      pointerY: event.clientY,
      origin: panel,
      columnWidth: (rect.width + grid.gap) / grid.columns,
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
        : { ...drag.origin, w: drag.origin.w + across, h: drag.origin.h + down }
    setPreview(clampPlacement(next, grid.columns))
  }

  // While a card is being dragged, the others make room immediately. Waiting for the drop made
  // the dragged card look as if it had gone behind the card it was over.
  const arranged = useMemo(
    () => (drag && preview ? settle(panels, preview, grid.columns) : panels),
    [drag, preview, panels, grid.columns],
  )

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
      data-editable={editable || undefined}
      data-dragging={drag ? drag.mode : undefined}
      style={{
        gridTemplateColumns: `repeat(${grid.columns}, minmax(0, 1fr))`,
        gridAutoRows: `${grid.rowHeight}px`,
        gap: `${grid.gap}px`,
      }}
    >
      {arranged.map((panel) => {
        const shown = preview && preview.id === panel.id ? preview : panel
        // A text panel may have no title at all: its body is the title, and an empty header is
        // better than the platform's word for a panel nobody named.
        const title =
          pickText(panel.title, locale, panel.defaultLocale) ??
          (panel.viz.kind === 'text' ? '' : t('dashboards.untitledPanel'))
        const chromeOf = chrome[panel.id]
        const header = shown.viz.header
        const headStyle = header
          ? { background: header.fill, color: headerInk(header) }
          : undefined
        return (
          <section
            key={panel.id}
            className="wb-dashboard-card"
            data-active={preview?.id === panel.id ? '' : undefined}
            data-dragging={preview?.id === panel.id ? '' : undefined}
            style={{
              gridColumn: `${shown.x + 1} / span ${shown.w}`,
              gridRow: `${Math.max(1, shown.y - yOffset + 1)} / span ${shown.h}`,
            }}
          >
            <header
              className="wb-dashboard-card-head"
              data-header={header ? '' : undefined}
              style={headStyle}
              onPointerDown={begin(panel, 'move')}
              onPointerMove={move}
              onPointerUp={end}
              onPointerCancel={end}
            >
              {/* The name is text, not a button: the whole strip is the handle a card is dragged
                  by, and a button inside it turns every drag into a click on release. */}
              <span className="wb-dashboard-card-title" title={title}>{title}</span>
              {editable ? <span className="wb-dashboard-card-placement" aria-hidden="true">{shown.w} × {shown.h}</span> : null}
              {/* What the answer cost and what can be done with it, on the header's own line and
                  only while the card is looked at. A dashboard of six cards with six control strips is
                  a wall of chrome; the numbers are there when a finger is on one. */}
              <span className="wb-dashboard-card-tools">
                {/* A duration is said only where work was done: a live ask was timed; a stored
                    answer was not, and saying "0 ms" would time something nobody waited for. */}
                {chromeOf?.elapsedMs !== undefined ? (
                  <span className="wb-dashboard-card-meta">{`${chromeOf.elapsedMs} ms`}</span>
                ) : null}
                {chromeOf?.refreshing ? (
                  <span className="wb-dashboard-card-meta">{t('workbench.chartReading')}</span>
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
                <button
                  type="button"
                  className="wb-dashboard-card-act"
                  aria-label={t('workbench.chartCopyImage')}
                  title={t('workbench.chartCopyImage')}
                  onClick={(event) => {
                    const chart = event.currentTarget.closest('.wb-dashboard-card')?.querySelector('.wb-chart')
                    if (!chart) return
                    const rect = event.currentTarget.getBoundingClientRect()
                    chart.dispatchEvent(
                        new MouseEvent('contextmenu', {
                          bubbles: true,
                          cancelable: true,
                          clientX: rect.left,
                          clientY: rect.bottom,
                      }),
                    )
                  }}
                >
                  <DownloadIcon size={13} />
                </button>
                {chromeOf?.canRefresh ? (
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
                {editable && sections.length > 0 ? (
                  <Menu
                    label={t('dashboards.moveToSection')}
                    panelWidth={200}
                    trigger={
                      <button
                        type="button"
                        className="wb-dashboard-card-act"
                        aria-label={t('dashboards.moveToSection')}
                        title={t('dashboards.moveToSection')}
                      >
                        <FolderIcon size={13} />
                      </button>
                    }
                    items={[
                      {
                        label: t('dashboards.ungrouped'),
                        checked: !panel.section,
                        onSelect: () => onMoveToSection(panel, ''),
                      },
                      ...sections.map((section) => ({
                        label: section.title,
                        checked: panel.section === section.id,
                        onSelect: () => onMoveToSection(panel, section.id),
                      })),
                    ]}
                  />
                ) : null}
                {editable ? (
                  <Menu
                    label={t('dashboards.copyPanel')}
                    panelWidth={200}
                    trigger={
                      <button
                        type="button"
                        className="wb-dashboard-card-act"
                        aria-label={t('dashboards.copyPanel')}
                        title={t('dashboards.copyPanel')}
                      >
                        <CopyIcon size={13} />
                      </button>
                    }
                    items={[
                      { label: t('dashboards.duplicatePanelHere'), onSelect: () => onDuplicate(panel) },
                      { label: t('dashboards.copyPanelToAnotherBoard'), onSelect: () => onCopy(panel) },
                    ]}
                  />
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
              </span>
            </header>
            <div className="wb-dashboard-card-body" data-kind={shown.viz.kind}>
              {renderPanel(panel, (next) =>
                setChrome((current) =>
                  current[panel.id] === next ? current : { ...current, [panel.id]: next },
                ),
              )}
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
