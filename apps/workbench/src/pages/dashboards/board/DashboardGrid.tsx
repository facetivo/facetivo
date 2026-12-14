import { useMemo, useRef, useState, type CSSProperties, type KeyboardEvent, type PointerEvent as ReactPointerEvent, type ReactNode } from 'react'
import { useI18n } from '@console/i18n'
import { Menu, type MenuItem } from '@console/components/ui'
import { CodeIcon, CopyIcon, FolderIcon, PencilIcon, RefreshIcon, TrashIcon } from '@console/components/icons'
import type { DashboardPanel, DashboardSection } from '@console/types'
import type { ChartChrome } from '../../../chart-spec/render/ChartCard'
import { fieldLabelsOf, pickText, structuredChartTitle } from '../../../chart-spec/model/text'
import { headerInk } from '../../../chart-spec/model/header'
import { GRID, clampPlacement, settle } from '../model/dashboard'
import { CardAction } from './CardAction'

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
  onMoveToSection,
  canMoveToSection,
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
  onMoveToSection?: (panel: DashboardPanel, sectionId: string) => void
  canMoveToSection?: (panel: DashboardPanel, sectionId: string) => boolean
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
    if (!editable || !onPlace || !event.isPrimary || event.button !== 0) return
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
        : { ...drag.origin, w: Math.min(grid.columns - drag.origin.x, drag.origin.w + across), h: drag.origin.h + down }
    const placed = clampPlacement(next, grid.columns)
    const { x, y, w, h } = drag.origin
    setPreview(placed.x === x && placed.y === y && placed.w === w && placed.h === h ? null : placed)
  }

  // Keep the DOM order fixed while a header has pointer capture, even when the cards swap rows.
  const ordered = useMemo(() => [...panels].sort((a, b) => a.y - b.y || a.x - b.x), [panels])
  const arranged = useMemo(() => preview ? settle(ordered, preview, grid.columns) : ordered, [ordered, preview, grid.columns])

  const keyboardMove = (event: KeyboardEvent<HTMLElement>, panel: DashboardPanel) => {
    if (event.target !== event.currentTarget || !editable || !onPlace || event.altKey || event.metaKey || event.ctrlKey) return
    const dx = Number(event.key === 'ArrowRight') - Number(event.key === 'ArrowLeft')
    const dy = Number(event.key === 'ArrowDown') - Number(event.key === 'ArrowUp')
    const fill = event.shiftKey && event.key === 'End'
    if (!dx && !dy && !fill) return
    event.preventDefault()
    const next = { ...panel }
    if (fill) {
      next.x = 0
      next.w = grid.columns
    } else if (event.shiftKey) {
      next.w = Math.min(grid.columns - panel.x, panel.w + dx)
      next.h += dy
    } else if (dy) {
      // In a compact layout an up/down step crosses the neighbouring card, even if it is tall.
      const rows = panels.filter((peer) => (peer.y - panel.y) * dy > 0 &&
        peer.x < panel.x + panel.w && peer.x + peer.w > panel.x).map((peer) => peer.y)
      if (!rows.length) return
      next.y = dy > 0 ? Math.min(...rows) : Math.max(...rows)
    } else next.x += dx
    onPlace(clampPlacement(next, grid.columns))
  }

  const cancel = () => {
    setDrag(null)
    setPreview(null)
  }
  const end = () => {
    if (editable && drag && preview) onPlace?.(preview)
    cancel()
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
      {ordered.map((panel, index) => {
        const moves = sections.filter((section) => canMoveToSection?.(panel, section.id))
        const canDetach = canMoveToSection?.(panel, '')
        const shown = arranged[index]
        // A text panel may have no title at all: its body is the title, and an empty header is
        // better than the platform's word for a panel nobody named.
        const chromeOf = chrome[panel.id]
        const title = pickText(panel.title, locale, panel.defaultLocale) ?? chromeOf?.title ??
          (panel.viz.kind === 'text' ? '' :
            structuredChartTitle(panel, fieldLabelsOf(undefined, panel.question, { semantic: true }), locale) ?? t('dashboards.untitledPanel'))
        const destinations: MenuItem[] = moves.map((section) => ({
          id: section.id, label: t('dashboards.moveToNamedSection', { name: section.title }),
          onSelect: () => onMoveToSection?.(panel, section.id),
        }))
        if (canDetach) destinations.push({ label: t('dashboards.removeFromSection'), onSelect: () => onMoveToSection?.(panel, '') })
        const header = shown.viz.header
        const headStyle = header
          ? { background: header.fill, color: headerInk(header) }
          : undefined
        return (
          <section
            key={panel.id}
            className="wb-dashboard-card"
            tabIndex={editable ? 0 : undefined}
            aria-label={title || t('dashboards.textPanel')}
            aria-description={editable ? t('dashboards.positionKeys') : undefined}
            onKeyDown={(event) => keyboardMove(event, panel)}
            data-kind={shown.viz.kind}
            data-reading={chromeOf?.refreshing || undefined}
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
              onPointerCancel={cancel} onLostPointerCapture={cancel}
            >
              {/* The name is text, not a button: the whole strip is the handle a card is dragged
                  by, and a button inside it turns every drag into a click on release. */}
              <span className="wb-dashboard-card-title" title={title}>{title}</span>
              {preview?.id === panel.id ? <span className="wb-dashboard-card-placement" aria-hidden="true">{shown.w} × {shown.h}</span> : null}
              <span className="wb-dashboard-card-tools">
                {editable ? <>
                  {onOpen && <CardAction label={t('dashboards.editPanel')} onClick={() => onOpen(panel)}><PencilIcon size={14} /></CardAction>}
                  {onDuplicate && <CardAction label={t('dashboards.duplicatePanel')} onClick={() => onDuplicate(panel)}><CopyIcon size={14} /></CardAction>}
                  {destinations.length === 1 ? <CardAction label={destinations[0].label} onClick={destinations[0].onSelect}>
                    <FolderIcon size={14} />
                  </CardAction> : destinations.length > 1 ? <Menu label={t('dashboards.moveToSection')} items={destinations}
                    trigger={<button type="button" className="wb-dashboard-card-act" title={t('dashboards.moveToSection')}>
                      <FolderIcon size={14} />
                    </button>} /> : null}
                  {onRemove && <CardAction label={t('dashboards.removePanel')} onClick={() => onRemove(panel)}><TrashIcon size={14} /></CardAction>}
                </> : chromeOf ? <ReadingTools chrome={chromeOf} /> : null}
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
                onPointerCancel={cancel} onLostPointerCapture={cancel}
              />
            ) : null}
          </section>
        )
      })}
    </div>
  )
}

function ReadingTools({ chrome }: { chrome: ChartChrome }) {
  const { t } = useI18n()
  const refresh = t('workbench.chartRefresh')
  const timing = chrome.elapsedMs === undefined ? refresh : `${refresh} · ${chrome.elapsedMs} ms`
  return <>
    {chrome.canRefresh && <CardAction label={timing} aria-label={refresh} onClick={chrome.refresh}
      disabled={chrome.refreshing}><RefreshIcon size={14} /></CardAction>}
    {chrome.hasSql && <CardAction label={t('workbench.chartSql')} aria-expanded={chrome.sqlOpen}
      onClick={chrome.toggleSql}><CodeIcon size={15} /></CardAction>}
    {chrome.copyPicture && <CardAction label={t('workbench.chartCopyImage')} onClick={chrome.copyPicture}>
      <CopyIcon size={14} />
    </CardAction>}
  </>
}
