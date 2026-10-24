import { useEffect, useState, type RefObject } from 'react'
import { createPortal } from 'react-dom'
import type { Preset } from '@console/types'

// The panel is portalled and positioned from the box it belongs to, for the same reason the model
// picker is: the composer clips its own overflow, so a list rendered inside it would be cut off at
// the rounded edge.
export function PresetCommands({
  open,
  items,
  index,
  anchor,
  onPick,
}: {
  open: boolean
  items: Preset[]
  index: number
  anchor: RefObject<HTMLElement | null>
  onPick: (preset: Preset) => void
}) {
  const [placed, setPlaced] = useState<{ bottom: number; left: number; width: number } | null>(null)

  useEffect(() => {
    if (!open || !anchor.current) {
      setPlaced(null)
      return
    }
    const place = () => {
      const rect = anchor.current?.getBoundingClientRect()
      if (!rect) return
      setPlaced({
        bottom: window.innerHeight - rect.top + 6,
        left: rect.left,
        width: Math.max(280, Math.min(rect.width, 520)),
      })
    }
    place()
    window.addEventListener('resize', place)
    window.addEventListener('scroll', place, true)
    return () => {
      window.removeEventListener('resize', place)
      window.removeEventListener('scroll', place, true)
    }
  }, [open, anchor])

  if (!open || !placed || items.length === 0) return null

  return createPortal(
    <div
      className="wb-commands"
      style={{ bottom: placed.bottom, left: placed.left, width: placed.width }}
      // The list is chosen with the keyboard; the pointer is a shortcut, not the only way.
      role="listbox"
      aria-label="presets"
    >
      {items.map((preset, at) => (
        <button
          key={preset.id}
          type="button"
          role="option"
          aria-selected={at === index}
          className={`wb-command${at === index ? ' is-active' : ''}`}
          // Mouse down rather than click: click would fire after the box lost focus, and the
          // keystroke that follows would land somewhere else.
          onMouseDown={(event) => {
            event.preventDefault()
            onPick(preset)
          }}
        >
          <span className="wb-command-key">/{preset.key}</span>
          <span className="wb-command-title">{preset.title}</span>
          <span className="wb-command-kind">{preset.kind}</span>
        </button>
      ))}
    </div>,
    document.body,
  )
}
