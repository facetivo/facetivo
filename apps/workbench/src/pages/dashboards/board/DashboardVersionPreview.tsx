import { useI18n } from '@console/i18n'
import type { DashboardPanel, DashboardVersion } from '@console/types'
import { TextBody } from '../../../chart-spec/render/ChartCard'
import { pickText } from '../../../chart-spec/model/text'
import { chartTypeLabels } from '../explore/ChartTypes'
import { parseDashboardBody } from '../model/dashboard'
import { DashboardGrid } from './DashboardGrid'

export function DashboardVersionPreview({ version }: { version: DashboardVersion }) {
  const { t, locale } = useI18n()
  let body
  try {
    body = parseDashboardBody(version.body)
  } catch {
    return <p role="status">{t('history.dashboardPreviewUnavailable')}</p>
  }
  const { grid, panels, sections = [], theme } = body
  const blocks = [undefined, ...sections]
    .map((section) => {
      const children = panels.filter((panel) => panel.section === section?.id)
      const firstRow = children.length ? Math.min(...children.map((panel) => panel.y)) : 0
      return { section, children, firstRow, row: section?.y ?? (children.length ? firstRow : Infinity) }
    }).filter(({ section, children }) => section || children.length > 0)
    .sort((a, b) => a.row - b.row || Number(Boolean(b.section)) - Number(Boolean(a.section)))

  const renderPanel = (panel: DashboardPanel) => panel.viz.kind === 'text' ? <TextBody viz={panel.viz} /> :
    <div className="wb-version-history-panel-type">{t(chartTypeLabels[panel.viz.kind])}</div>

  return <div className="wb-dashboard-content wb-version-history-dashboard">
    {version.description ? <p>{version.description}</p> : null}
    <p className="wb-field-hint">{t('history.dashboardPreviewHint')}</p>
    {blocks.length ? <div className="wb-dashboard-board" data-palette={theme?.palette}>
      {blocks.map(({ section, children, firstRow }) => {
        const placed = children.length ? <DashboardGrid panels={children} grid={grid} editable={false} yOffset={firstRow}
          renderPanel={renderPanel} /> : <p className="wb-dashboard-section-empty">{t('dashboards.emptySection')}</p>
        if (!section) return <div key="root">{placed}</div>
        return <details key={section.id} className="wb-dashboard-section" open={!section.collapsed}>
          <summary className="wb-dashboard-section-head">{section.title}</summary>
          {section.filters?.length ? <p className="wb-field-hint wb-version-history-filters">{section.filters.map((filter) =>
            pickText(filter.name, locale) || filter.slot.field).join(' · ')}</p> : null}
          {placed}
        </details>
      })}
    </div> : <p>{t('dashboards.emptySection')}</p>}
  </div>
}
