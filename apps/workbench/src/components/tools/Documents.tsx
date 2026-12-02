import { ArrowUpRightIcon } from '@console/components/icons'
import Markdown from '../content/Markdown'
import HtmlDocument from '../documents/HtmlDocument'
import { useI18n } from '@console/i18n'
import { Chip, Note, count, list, object, text } from './shared'

const PREVIEW_LINES = 12

/** The opening lines of a markdown page — a preview is read, not parsed. */
function preview(body: string): string {
  const lines = body.split('\n')
  const head = lines.slice(0, PREVIEW_LINES)
  const rest = lines.length - head.length
  return rest > 0 ? `${head.join('\n')}\n…` : head.join('\n')
}

/** One page, after it was read or written: what it is called, what it says, where it lives. */
export function DocumentView({
  result,
  onOpen,
}: {
  result: Record<string, unknown>
  onOpen?: (documentId: string) => void
}) {
  const page = 'document' in result ? object(result.document) : result
  const artifact = object(page.artifact ?? result.artifact)
  const slug = text(page.slug)
  const title = text(page.title)
  const format = text(page.format)
  const body = text(page.body) ?? text(page.content) ?? text(page.markdown)
  const documentId = text(artifact.documentId) ?? text(page.documentId)
  const { t } = useI18n()

  if (!title && !slug && !body) return null

  return (
    <div className="tool-doc">
      <div className="tool-doc-head">
        <span className="tool-doc-title">{title ?? slug}</span>
        {format === 'html' ? <Chip>{t('tools.staticPreview')}</Chip> : null}
        {onOpen && documentId ? (
          <button type="button" className="tool-link" onClick={() => onOpen(documentId)}>
            <ArrowUpRightIcon size={12} />
            {t('workbench.openAsPage')}
          </button>
        ) : null}
      </div>
      {/* Tool results show only static previews; the document page handles permission to run. */}
      {body && format === 'html' ? (
        <div className="tool-doc-body tool-doc-frame">
          <HtmlDocument text={body} />
        </div>
      ) : body ? (
        <div className="tool-doc-body">
          <Markdown text={preview(body)} />
        </div>
      ) : null}
    </div>
  )
}

/** The tree a run was given: slug, title, format, and what a page sits inside. */
export function DocumentListView({
  result,
  onOpen,
}: {
  result: Record<string, unknown>
  onOpen?: (documentId: string) => void
}) {
  const { t } = useI18n()
  const pages = list(result.pages).map(object)
  if (pages.length === 0) return null
  return (
    <div className="tool-doclist">
      {pages.map((page) => {
        const id = text(page.documentId)
        const title = text(page.title) ?? text(page.slug) ?? t('docs.untitled')
        return (
          <div className="tool-doclist-row" key={id ?? title}>
            <span className="tool-doclist-title">{title}</span>
            {text(page.inside) ? <span className="tool-note">{t('tools.inside', { name: text(page.inside)! })}</span> : null}
            {onOpen && id ? (
              <button type="button" className="tool-link" onClick={() => onOpen(id)}>
                <ArrowUpRightIcon size={12} />
                {t('workbench.openAsPage')}
              </button>
            ) : null}
          </div>
        )
      })}
    </div>
  )
}

/** A dashboard: its name, how many panels, and the panels themselves when they were read. */
export function DashboardView({
  result,
  onOpen,
}: {
  result: Record<string, unknown>
  onOpen?: (dashboardId: string) => void
}) {
  const { t } = useI18n()
  const many = list(result.dashboards).map(object)
  if (many.length > 0) {
    return (
      <div className="tool-doclist">
        {many.map((one, index) => (
          <div className="tool-doclist-row" key={text(one.dashboardId) ?? index}>
            <span className="tool-doclist-title">{text(one.name) ?? text(one.dashboardId) ?? t('dashboards.untitled')}</span>
            {count(one.panelCount) === undefined ? null : (
              <span className="tool-chip">{t('dashboards.panelCount', { count: count(one.panelCount)! })}</span>
            )}
          </div>
        ))}
      </div>
    )
  }

  const dashboard = 'dashboard' in result ? object(result.dashboard) : result
  const panels = list(result.panels ?? dashboard.panels).map(object)
  const id = text(dashboard.dashboardId) ?? text(dashboard.id)
  const name = text(dashboard.name)
  const description = text(dashboard.description)
  const panelCount = count(dashboard.panelCount) ?? (panels.length || undefined)

  if (!name && panels.length === 0) return null

  return (
    <div className="tool-dashboard">
      <div className="tool-doc-head">
        <span className="tool-doc-title">{name ?? t('dashboards.untitled')}</span>
        <Chip>{panelCount === undefined ? undefined : t('dashboards.panelCount', { count: panelCount })}</Chip>
        {onOpen && id ? (
          <button type="button" className="tool-link" onClick={() => onOpen(id)}>
            <ArrowUpRightIcon size={12} />
            {t('workbench.openAsPage')}
          </button>
        ) : null}
      </div>
      {description ? <Note>{description}</Note> : null}
      {panels.length > 0 ? (
        <div className="tool-doclist">
          {panels.map((panel, index) => (
            <div className="tool-doclist-row" key={text(panel.panelId) ?? index}>
              <span className="tool-doclist-title">{text(panel.title) ?? text(panel.dataset) ?? t('dashboards.untitledPanel')}</span>
              <Chip>{text(panel.viz)}</Chip>
            </div>
          ))}
        </div>
      ) : null}
    </div>
  )
}
