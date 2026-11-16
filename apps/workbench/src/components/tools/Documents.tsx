import { ArrowUpRightIcon } from '@console/components/icons'
import Markdown from '../Markdown'
import ScriptedDocument from '../documents/ScriptedDocument'
import { useTheme } from '@console/state/theme'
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
  const { choice: theme } = useTheme()

  if (!title && !slug && !body) return null

  return (
    <div className="tool-doc">
      <div className="tool-doc-head">
        <span className="tool-doc-title">{title ?? slug}</span>
        {format === 'html' ? <Chip>runs scripts</Chip> : null}
        {onOpen && documentId ? (
          <button type="button" className="tool-link" onClick={() => onOpen(documentId)}>
            <ArrowUpRightIcon size={12} />
            Open
          </button>
        ) : null}
      </div>
      {/* Read the way the page will be read: markdown set as markdown, an html page drawn in the same
          sandboxed frame the document page uses — a preview of the page, not of its source. */}
      {body && format === 'html' ? (
        <div className="tool-doc-body tool-doc-frame">
          <ScriptedDocument text={body} title={title ?? slug ?? 'page'} theme={theme} />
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
  const pages = list(result.pages).map(object)
  if (pages.length === 0) return null
  return (
    <div className="tool-doclist">
      {pages.map((page) => {
        const id = text(page.documentId)
        const title = text(page.title) ?? text(page.slug) ?? 'untitled'
        return (
          <div className="tool-doclist-row" key={id ?? title}>
            <span className="tool-doclist-title">{title}</span>
            {text(page.inside) ? <span className="tool-note">inside {text(page.inside)}</span> : null}
            {onOpen && id ? (
              <button type="button" className="tool-link" onClick={() => onOpen(id)}>
                <ArrowUpRightIcon size={12} />
                Open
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
  const many = list(result.dashboards).map(object)
  if (many.length > 0) {
    return (
      <div className="tool-doclist">
        {many.map((one, index) => (
          <div className="tool-doclist-row" key={text(one.dashboardId) ?? index}>
            <span className="tool-doclist-title">{text(one.name) ?? text(one.dashboardId) ?? 'dashboard'}</span>
            {count(one.panelCount) === undefined ? null : (
              <span className="tool-chip">{count(one.panelCount)} panels</span>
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
        <span className="tool-doc-title">{name ?? 'dashboard'}</span>
        <Chip>{panelCount === undefined ? undefined : `${panelCount} panels`}</Chip>
        {onOpen && id ? (
          <button type="button" className="tool-link" onClick={() => onOpen(id)}>
            <ArrowUpRightIcon size={12} />
            Open
          </button>
        ) : null}
      </div>
      {description ? <Note>{description}</Note> : null}
      {panels.length > 0 ? (
        <div className="tool-doclist">
          {panels.map((panel, index) => (
            <div className="tool-doclist-row" key={text(panel.panelId) ?? index}>
              <span className="tool-doclist-title">{text(panel.title) ?? text(panel.dataset) ?? 'panel'}</span>
              <Chip>{text(panel.viz)}</Chip>
            </div>
          ))}
        </div>
      ) : null}
    </div>
  )
}
