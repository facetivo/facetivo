import { Chip, list, object, text } from './shared'

/**
 * A preset says which flow a conversation is running and which constraints are in force. Installing
 * one is a change to that set, so it reads as the change — key, kind and whether it replaced something
 * — rather than as an object with four fields.
 */
export function PresetView({ result }: { result: Record<string, unknown> }) {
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
              <Chip>{kind ?? 'preset'}</Chip>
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
  const action = dropped ? 'removed' : 'installed'

  return (
    <div className="tool-line">
      <Chip>{action}</Chip>
      <code className="tool-key">{key}</code>
      {kind ? <span className="tool-note">{kind}</span> : null}
      {replaced ? <span className="tool-note">replacing {replaced}</span> : null}
    </div>
  )
}

/** A note is content and an id: the content is what a reader cares about. */
export function NoteView({ result }: { result: Record<string, unknown> }) {
  const notes = list(result.notes).map(object)
  if (notes.length > 0) {
    return (
      <div className="tool-doclist">
        {notes.map((note, index) => (
          <div className="tool-doclist-row" key={text(note.id) ?? index}>
            <span className="tool-doclist-title">{text(note.content) ?? text(note.text) ?? 'note'}</span>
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
  const used = typeof result.used === 'number' ? result.used : undefined
  const limit = typeof result.limit === 'number' ? result.limit : undefined
  if (used === undefined) return null
  const percent = limit ? Math.round((used / limit) * 100) : undefined
  // A budget is only news when it is nearly spent.
  if (percent === undefined || percent < 75) return null
  return (
    <div className="tool-line">
      <Chip>{`${percent}% context`}</Chip>
    </div>
  )
}
