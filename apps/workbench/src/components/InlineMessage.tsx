import { useState } from 'react'
import ImageLightbox from './ImageLightbox'
import { inlineTags, PICTURE_TAG } from '@console/lib/inlineTags'

/**
 * A message with pictures in it: `[[img:<id>]]` is a place a picture sits, so a badge goes there,
 * numbered by its position — four screenshots are still a conversation somebody can read. The bytes
 * are fetched when a badge is opened, and not before.
 */
export default function InlineMessage({ content }: { content: string }) {
  const pieces: Array<{ text?: string; id?: string; number?: number }> = []
  let cursor = 0
  let index = 0
  for (const found of inlineTags(content)) {
    if (found.tag !== PICTURE_TAG) continue
    if (found.start > cursor) pieces.push({ text: content.slice(cursor, found.start) })
    index += 1
    pieces.push({ id: found.value, number: index })
    cursor = found.end
  }
  if (cursor < content.length) pieces.push({ text: content.slice(cursor) })
  if (index === 0) return <p className="wb-msg-text">{content}</p>

  return (
    <p className="wb-msg-text">
      {pieces.map((piece, at) => piece.id
        ? <Picture key={`p${at}`} id={piece.id} number={piece.number ?? 0} />
        : piece.text ?? null)}
    </p>
  )
}

function Picture({ id, number }: { id: string; number: number }) {
  // The bytes are asked for when somebody opens it, not when the conversation is drawn.
  const [open, setOpen] = useState(false)
  return (
    <span className="wb-msg-pic">
      <button type="button" className="wb-msg-pic-badge" onClick={() => setOpen(true)}>图{number}</button>
      {open ? <ImageLightbox id={id} onClose={() => setOpen(false)} /> : null}
    </span>
  )
}
