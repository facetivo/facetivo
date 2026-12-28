import { ArrowUpRightIcon } from '@console/components/icons'
import Markdown from '../content/Markdown'
import HtmlDocument from '../documents/HtmlDocument'
import { useI18n } from '@console/i18n'
import { pickText } from '../../chart-spec/model/text'
import { Chip, Note, list, object, text } from './shared'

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
  const partial = page.partial === true
  const body = text(page.body) ?? text(page.content) ?? text(page.markdown)
  const documentId = text(artifact.documentId) ?? text(page.documentId)
  const { t } = useI18n()

  if (!title && !slug && !body) return null

  return (
    <div className="tool-doc">
      <div className="tool-doc-head">
        <span className="tool-doc-title">{title ?? slug}</span>
        {partial ? <Chip>{t('tools.excerpt')}</Chip> : body && format === 'html' ? <Chip>{t('tools.staticPreview')}</Chip> : null}
        {onOpen && documentId ? (
          <button type="button" className="tool-link" onClick={() => onOpen(documentId)}>
            <ArrowUpRightIcon size={12} />
            {t('workbench.openAsPage')}
          </button>
        ) : null}
      </div>
      {/* The tool card summarizes the result. Open the document for its interactive renderer. */}
      {body && partial ? (
        <pre className="tool-doc-body">{body}</pre>
      ) : body && format === 'html' ? (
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

/** A dashboard summary and its panels when available. */
export function DashboardView({
  result,
  onOpen,
}: {
  result: Record<string, unknown>
  onOpen?: (dashboardId: string, groupId?: string | null) => void
}) {
  const { t, locale } = useI18n()
  const open = (id: string | undefined, value: unknown) => onOpen && id ? (
    <button type="button" className="tool-link" onClick={() => onOpen(id, value === null ? null : text(value))}>
      <ArrowUpRightIcon size={12} aria-hidden="true" />
      {t('artifacts.openDashboard')}
    </button>
  ) : null
  const many = list(result.dashboards).map(object)
  if (many.length > 0) {
    return (
      <div className="tool-doclist">
        {many.map((one, index) => (
          <div className="tool-doclist-row" key={text(one.dashboardId) ?? index}>
            <span className="tool-doclist-title">{text(one.name) ?? t('dashboards.untitled')}</span>
            {open(text(one.dashboardId), one.groupId)}
          </div>
        ))}
      </div>
    )
  }

  const dashboard = 'dashboard' in result ? object(result.dashboard) : result
  const panels = list(dashboard.panelIndex ?? result.panelIndex ?? result.panels ?? dashboard.panels).map(object)
  const sections = list(dashboard.sectionIndex ?? result.sectionIndex ?? result.sections ?? dashboard.sections).map(object)
  const partial = dashboard.partial === true || result.partial === true
  const id = text(dashboard.dashboardId) ?? text(dashboard.id)
  const name = text(dashboard.name)
  const description = text(dashboard.description)

  if (!name && panels.length === 0 && sections.length === 0) return null

  return (
    <div className="tool-dashboard" data-partial={partial}>
      <div className="tool-doc-head">
        <span className="tool-doc-title">{name ?? t('dashboards.untitled')}</span>
        {partial ? <Chip>{t('tools.selectedContent')}</Chip> : null}
        {open(id, dashboard.groupId)}
      </div>
      {description ? <Note>{description}</Note> : null}
      {panels.length === 0 && sections.length > 0 ? (
        <div className="tool-doclist">
          {sections.map((section) => (
            <div className="tool-doclist-row" key={text(section.id)}>
              <span className="tool-doclist-title">{text(section.title) ?? text(section.id)}</span>
            </div>
          ))}
        </div>
      ) : null}
      {panels.length > 0 ? (
        <div className="tool-doclist">
          {panels.map((panel, index) => {
            const translations = Object.fromEntries(Object.entries(object(panel.title))
              .filter((entry): entry is [string, string] => typeof entry[1] === 'string'))
            const title = pickText(text(panel.title) ?? translations, locale, text(panel.defaultLocale))
            return <div className="tool-doclist-row" key={text(panel.id) ?? text(panel.panelId) ?? index}>
              <span className="tool-doclist-title">{title ?? text(panel.preview) ?? text(panel.dataset) ?? t('dashboards.untitledPanel')}</span>
            </div>
          })}
        </div>
      ) : null}
    </div>
  )
}
