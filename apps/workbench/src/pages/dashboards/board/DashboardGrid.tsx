import { useMemo, useRef, useState, type CSSProperties, type PointerEvent as ReactPointerEvent, type ReactNode } from 'react'
import { useI18n } from '@console/i18n'
import { Menu, type MenuItem } from '@console/components/ui'
import { CopyIcon, DownloadIcon, FolderIcon, MoreIcon, PencilIcon, RefreshIcon, TrashIcon } from '@console/components/icons'
import type { DashboardPanel, DashboardSection } from '@console/types'
import type { ChartChrome } from '../../../chart-spec/render/ChartCard'
import { fieldLabelsOf, pickText, structuredChartTitle } from '../../../chart-spec/model/text'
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
  canMoveToSection,
  renderPanelActions,
  renderPanel,
}: {
  panels: DashboardPanel[]
  grid?: { columns: number; rowHeight: number; gap: number }
  editable: boolean
  /** The first grid row drawn; a section's panels keep board coordinates but start at its own top. */
  yOffset?: number
  sections?: DashboardSection[]
  onPlace?: (panel: DashboardPanel) => void
  onOpen?: (panel: DashboardPanel) => void
  onRemove?: (panel: DashboardPanel) => void
  onDuplicate?: (panel: DashboardPanel) => void
  onCopy?: (panel: DashboardPanel) => void
  onMoveToSection?: (panel: DashboardPanel, sectionId: string) => void
  canMoveToSection?: (panel: DashboardPanel, sectionId: string) => boolean
  renderPanelActions?: (panel: DashboardPanel, chrome: ChartChrome | null | undefined) => ReactNode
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
    if (!host || getComputedStyle(host).gridTemplateColumns.trim().split(/\s+/).length === 1) return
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
    () => [...(drag && preview ? settle(panels, preview, grid.columns) : panels)]
      .sort((left, right) => left.y - right.y || left.x - right.x),
    [drag, preview, panels, grid.columns],
  )

  const end = () => {
    // A press that never moved is a click, and a click on a panel opens it rather than restating
    // where it already is.
    if (drag && preview) onPlace?.(preview)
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
        '--dashboard-columns': grid.columns,
        '--dashboard-row-height': `${grid.rowHeight}px`,
        gap: `${grid.gap}px`,
      } as CSSProperties}
    >
      {arranged.map((panel) => {
        const moves = sections.filter((section) => canMoveToSection?.(panel, section.id))
        const canDetach = canMoveToSection?.(panel, '')
        const shown = preview && preview.id === panel.id ? preview : panel
        // A text panel may have no title at all: its body is the title, and an empty header is
        // better than the platform's word for a panel nobody named.
        const chromeOf = chrome[panel.id]
        const title = pickText(panel.title, locale, panel.defaultLocale) ?? chromeOf?.title ??
          (panel.viz.kind === 'text' ? '' :
            structuredChartTitle(panel, fieldLabelsOf(undefined, panel.question, { semantic: true }), locale) ?? t('dashboards.untitledPanel'))
        const menu: MenuItem[] = [
          ...(chromeOf?.canRefresh ? [{ label: t('workbench.chartRefresh'), icon: <RefreshIcon size={13} />,
            onSelect: chromeOf.refresh, disabled: chromeOf.refreshing }] : []),
          ...(chromeOf?.hasSql ? [{ label: t('workbench.chartSql'), onSelect: chromeOf.toggleSql }] : []),
          ...(chromeOf?.exportPicture ? [
            { label: t('workbench.chartCopyImage'), icon: <CopyIcon size={13} />, onSelect: () => chromeOf.exportPicture?.(false) },
            { label: t('workbench.chartDownloadImage'), icon: <DownloadIcon size={13} />, onSelect: () => chromeOf.exportPicture?.(true) },
          ] : []),
        ]
        if (editable) {
          if (canDetach) menu.push({ label: t('dashboards.removeFromSection'), icon: <FolderIcon size={13} />, onSelect: () => onMoveToSection?.(panel, '') })
          for (const section of moves) {
            menu.push({ label: t('dashboards.moveToNamedSection', { name: section.title }), icon: <FolderIcon size={13} />,
              onSelect: () => onMoveToSection?.(panel, section.id) })
          }
          menu.push(
            { label: t('dashboards.duplicatePanelHere'), onSelect: () => onDuplicate?.(panel) },
            { label: t('dashboards.copyPanelToAnotherBoard'), onSelect: () => onCopy?.(panel) },
            { label: t('dashboards.removePanel'), icon: <TrashIcon size={13} />, tone: 'danger', onSelect: () => onRemove?.(panel) },
          )
        }
        const header = shown.viz.header
        const panelActions = renderPanelActions?.(panel, chromeOf)
        const headStyle = header
          ? { background: header.fill, color: headerInk(header) }
          : undefined
        return (
          <section
            key={panel.id}
            className="wb-dashboard-card"
            data-kind={shown.viz.kind}
            data-active={preview?.id === panel.id ? '' : undefined}
            data-dragging={preview?.id === panel.id ? '' : undefined}
            style={{
              '--dashboard-card-column': `${shown.x + 1} / span ${shown.w}`,
              '--dashboard-card-row': `${Math.max(1, shown.y - yOffset + 1)} / span ${shown.h}`,
            } as CSSProperties}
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
              {preview?.id === panel.id ? <span className="wb-dashboard-card-placement" aria-hidden="true">{shown.w} × {shown.h}</span> : null}
              {editable || menu.length || panelActions ? <span className="wb-dashboard-card-tools">
                {panelActions}
                {editable ? <button type="button" className="wb-dashboard-card-act"
                  aria-label={t('dashboards.editPanel')} title={t('dashboards.editPanel')} onClick={() => onOpen?.(panel)}>
                  <PencilIcon size={13} />
                </button> : null}
                {menu.length ? <Menu label={t('dashboards.panelActions', { name: title || t('dashboards.textPanel') })}
                  panelWidth={220} trigger={<button type="button" className="wb-dashboard-card-act"><MoreIcon size={15} /></button>}
                  header={chromeOf?.refreshing ? t('workbench.chartReading') : chromeOf?.elapsedMs === undefined ? undefined : `${chromeOf.elapsedMs} ms`}
                  items={menu} /> : null}
              </span> : null}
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
