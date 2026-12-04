import { useI18n } from '@console/i18n'
import { Link } from 'react-router-dom'
import { Chip, list, object, text } from './shared'

/**
 * A preset says which flow a conversation is running and which constraints are in force. Installing
 * one is a change to that set, so it reads as the change — key, kind and whether it replaced something
 * — rather than as an object with four fields.
 */
export function PresetView({ result }: { result: Record<string, unknown> }) {
  const { t } = useI18n()
  const presets = list(result.presets).map(object)
  if (presets.length > 0) {
    return (
      <div className="tool-doclist">
        {presets.map((preset, index) => {
          const key = text(preset.key) ?? text(preset.slug) ?? `#${index + 1}`
          const kind = text(preset.kind)
          const title = text(preset.title) ?? text(preset.name)
          return (
            <div className="tool-doclist-row" key={key + index}>
              <span className="tool-doclist-title">{title ?? key}</span>
              <Chip>{kind === 'playbook' ? t('handbook.playbooks') : kind === 'guideline' ? t('handbook.guidelines') : t('handbook.title')}</Chip>
              {title ? <code className="tool-key">{key}</code> : null}
            </div>
          )
        })}
      </div>
    )
  }

  const key = text(result.key)
  if (!key) return null
  const kind = text(result.kind)
  const replaced = text(result.replaced) ?? text(result.replacedKey)
  const dropped = text(result.dropped) ?? text(result.removed)
  const action = t(dropped ? 'tools.presetRemoved' : 'tools.presetInstalled')

  return (
    <div className="tool-line">
      <Chip>{action}</Chip>
      <code className="tool-key">{key}</code>
      {kind ? <span className="tool-note">{kind}</span> : null}
      {replaced ? <span className="tool-note">{t('tools.replacing', { title: replaced })}</span> : null}
    </div>
  )
}

export function BriefView({ result }: { result: Record<string, unknown> }) {
  const { t } = useI18n()
  const entries = (Array.isArray(result.items) ? list(result.items).map(object) : [result])
  if (!entries.length) return <p className="tool-note">{t('common.nothingMatches')}</p>
  return <div className="tool-doclist">
    {entries.map((entry, index) => {
      const title = text(entry.title)
      if (!title) return null
      const href = text(entry.href)
      return <div className="tool-doclist-row" key={text(entry.id) ?? index}>
        {href && /^\/s\/[\w-]+\/handbook\/[\w-]+\?tab=briefs$/.test(href)
          ? <Link className="tool-doclist-title" to={href}>{title}</Link>
          : <span className="tool-doclist-title">{title}</span>}
      </div>
    })}
  </div>
}

/** A note is content and an id: the content is what a reader cares about. */
export function NoteView({ result }: { result: Record<string, unknown> }) {
  const { t } = useI18n()
  const notes = list(result.notes).map(object)
  if (notes.length > 0) {
    return (
      <div className="tool-doclist">
        {notes.map((note, index) => (
          <div className="tool-doclist-row" key={text(note.id) ?? index}>
            <span className="tool-doclist-title">{text(note.content) ?? text(note.text) ?? t('workbench.note')}</span>
          </div>
        ))}
      </div>
    )
  }
  const content = text(result.content)
  if (!content) return null
  return <p className="tool-line-text">{content}</p>
}

/** Storing a result is a fact about bytes: how many, of what type, under which id. */
export function ObjectView({ result }: { result: Record<string, unknown> }) {
  const id = text(result.id) ?? text(result.key)
  const prefix = text(result.prefix)
  if (!id && !prefix) return null
  // Storing is bookkeeping: the reader sees the chart it enables, not the bytes. The id and size stay
  // in the JSON.
  return null
}

/** Context is a budget: what is in it, and how much of it is used. */
export function ContextView({ result }: { result: Record<string, unknown> }) {
  const { t } = useI18n()
  const used = typeof result.used === 'number' ? result.used : undefined
  const limit = typeof result.limit === 'number' ? result.limit : undefined
  if (used === undefined) return null
  const percent = limit ? Math.round((used / limit) * 100) : undefined
  // A budget is only news when it is nearly spent.
  if (percent === undefined || percent < 75) return null
  return (
    <div className="tool-line">
      <Chip>{t('workbench.contextUsage', { percent })}</Chip>
    </div>
  )
}
