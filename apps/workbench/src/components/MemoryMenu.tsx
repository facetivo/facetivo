import { useEffect, useId, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { PlusIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'

interface MemoryMenuProps {
  onOpen: (scope: 'memory' | 'note') => void
  /** Notes belong to a thread, so that row is not offered without one. */
  hasConversation: boolean
}

// The composer's left corner: one button, an expanding list, and the two things the assistant
// keeps. The list is not "add" — nothing here is attached to the turn; every row opens what it
// has already written down.
export default function MemoryMenu({ onOpen, hasConversation }: MemoryMenuProps) {
  const { t } = useI18n()
  const [anchor, setAnchor] = useState<{ left: number; bottom: number } | null>(null)
  const triggerRef = useRef<HTMLButtonElement>(null)
  const panelRef = useRef<HTMLDivElement>(null)
  const panelId = useId()
  const open = anchor !== null

  useEffect(() => {
    if (!open) return
    panelRef.current?.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus()
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') { event.preventDefault(); setAnchor(null); triggerRef.current?.focus() }
      if (event.key === 'Tab') setAnchor(null)
    }
    const place = () => {
      const rect = triggerRef.current?.getBoundingClientRect()
      if (rect) setAnchor({ left: Math.max(8, Math.min(rect.left, window.innerWidth - 256)), bottom: window.innerHeight - rect.top + 6 })
    }
    window.addEventListener('resize', place)
    window.addEventListener('scroll', place, true)
    const onPointer = (event: MouseEvent) => {
      const target = event.target as Node
      if (triggerRef.current?.contains(target) || panelRef.current?.contains(target)) return
      setAnchor(null)
    }
    document.addEventListener('keydown', onKey)
    document.addEventListener('mousedown', onPointer)
    return () => {
      document.removeEventListener('keydown', onKey)
      document.removeEventListener('mousedown', onPointer)
      window.removeEventListener('resize', place)
      window.removeEventListener('scroll', place, true)
    }
  }, [open])

  const toggle = () => {
    if (anchor) {
      setAnchor(null)
      return
    }
    const rect = triggerRef.current?.getBoundingClientRect()
    if (!rect) return
    setAnchor({ left: Math.max(8, rect.left), bottom: window.innerHeight - rect.top + 6 })
  }

  const pick = (scope: 'memory' | 'note') => {
    setAnchor(null)
    triggerRef.current?.focus()
    onOpen(scope)
  }

  return (
    <>
      <button
        ref={triggerRef}
        type="button"
        className="wb-add"
        aria-label={t('workbench.memory')}
        aria-haspopup="menu"
        aria-expanded={anchor !== null}
        aria-controls={anchor ? panelId : undefined}
        onKeyDown={(event) => { if (!anchor && (event.key === 'ArrowDown' || event.key === 'ArrowUp')) { event.preventDefault(); toggle() } }}
        title={t('workbench.memoryShortcut')}
        onClick={toggle}
      >
        <PlusIcon size={16} />
      </button>

      {anchor
        ? createPortal(
            <div
              ref={panelRef}
              className="wb-add-panel"
              role="menu"
              id={panelId}
              onKeyDown={(event) => {
                const buttons = [...(panelRef.current?.querySelectorAll<HTMLButtonElement>('button:not(:disabled)') ?? [])]
                const index = buttons.indexOf(document.activeElement as HTMLButtonElement)
                const next = event.key === 'Home' ? 0 : event.key === 'End' ? buttons.length - 1
                  : event.key === 'ArrowDown' ? (index + 1) % buttons.length
                  : event.key === 'ArrowUp' ? (index - 1 + buttons.length) % buttons.length : null
                if (next !== null) { event.preventDefault(); buttons[next]?.focus() }
              }}
              style={{ left: anchor.left, bottom: anchor.bottom }}
            >
              <div className="wb-add-group">{t('workbench.keptGroup')}</div>
              {/* The thread in hand first: inside a conversation, what this conversation
                  needed to keep is the question, and memory across threads is the wider
                  drawer behind it. */}
              <button
                type="button"
                role="menuitem"
                className="wb-add-row"
                disabled={!hasConversation}
                onClick={() => pick('note')}
              >
                <span className="wb-add-row-text">
                  <span className="wb-add-row-title">{t('workbench.note')}</span>
                  <span className="wb-add-row-meta">{t('workbench.noteKept')}</span>
                </span>
              </button>
              <button type="button" role="menuitem" className="wb-add-row" onClick={() => pick('memory')}>
                <span className="wb-add-row-text">
                  <span className="wb-add-row-title">{t('workbench.memory')}</span>
                  <span className="wb-add-row-meta">{t('workbench.memoryKept')}</span>
                </span>
              </button>
            </div>,
            document.body,
          )
        : null}
    </>
  )
}
