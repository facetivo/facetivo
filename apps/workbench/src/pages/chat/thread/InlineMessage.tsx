import { useState } from 'react'
import ImageLightbox from '../../../components/content/ImageLightbox'
import { inlineTags, PICTURE_TAG, tagHues, tagLabel } from '@console/lib/inlineTags'

/**
 * A message with pictures in it: `[[img:<id>]]` is a place a picture sits, so a badge goes there
 * carrying a short name for the picture — four screenshots are still a conversation somebody can
 * read. The bytes are fetched when a badge is opened, and not before.
 */
export default function InlineMessage({ content, objectUrl }: { content: string; objectUrl?: (id: string) => string }) {
  const pieces: Array<{ text?: string; id?: string; hue?: number }> = []
  let cursor = 0
  for (const found of inlineTags(content)) {
    if (found.tag !== PICTURE_TAG) continue
    if (found.start > cursor) pieces.push({ text: content.slice(cursor, found.start) })
    pieces.push({ id: found.value })
    cursor = found.end
  }
  if (cursor < content.length) pieces.push({ text: content.slice(cursor) })
  if (pieces.every((piece) => piece.id === undefined)) return <p className="wb-msg-text">{content}</p>

  // Attached before rendering, by position: reading a counter inside the map would make the hues
  // depend on how many times React renders the message.
  const hues = tagHues(pieces.flatMap((piece) => piece.id ?? []))
  let picture = 0
  for (const piece of pieces) if (piece.id) piece.hue = hues[picture++]

  return (
    <p className="wb-msg-text">
      {pieces.map((piece, at) => piece.id
        ? <Picture key={`p${at}`} id={piece.id} hue={piece.hue ?? 212} objectUrl={objectUrl} />
        : piece.text ?? null)}
    </p>
  )
}

function Picture({ id, hue, objectUrl }: { id: string; hue: number; objectUrl?: (id: string) => string }) {
  // The bytes are asked for when somebody opens it, not when the conversation is drawn.
  const [open, setOpen] = useState(false)
  const label = tagLabel(id)
  return (
    <span className="wb-msg-pic">
      <button type="button" className="wb-msg-pic-badge" title={label} aria-label={`Picture ${label}`}
        style={{ '--pic-hue': hue } as React.CSSProperties}
        onClick={() => setOpen(true)}>{label}</button>
      {open ? <ImageLightbox id={id} src={objectUrl?.(id)} onClose={() => setOpen(false)} /> : null}
    </span>
  )
}
