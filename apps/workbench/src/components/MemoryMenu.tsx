import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { PlusIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'

interface MemoryMenuProps {
  onOpen: (scope: 'memory' | 'note') => void
  onOpenPresets: () => void
  onOpenChannels: () => void
  /** Notes, presets and channels belong to a thread, so those rows are not offered without one. */
  hasConversation: boolean
}

// The composer's left corner: one button, an expanding list, and the two things the assistant
// keeps. The list is not "add" — nothing here is attached to the turn; every row opens what it
// has already written down.
export default function MemoryMenu({ onOpen, onOpenPresets, onOpenChannels, hasConversation }: MemoryMenuProps) {
  const { t } = useI18n()
  const [anchor, setAnchor] = useState<{ left: number; bottom: number } | null>(null)
  const triggerRef = useRef<HTMLButtonElement>(null)
  const panelRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!anchor) return
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setAnchor(null)
    }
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
    }
  }, [anchor])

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
              style={{ left: anchor.left, bottom: anchor.bottom }}
            >
              <div className="wb-add-group">{t('workbench.contextGroup')}</div>
              <button type="button" role="menuitem" className="wb-add-row" disabled={!hasConversation}
                onClick={() => { setAnchor(null); onOpenPresets() }}>
                <span className="wb-add-row-text">
                  <span className="wb-add-row-title">{t('presets.title')}</span>
                  <span className="wb-add-row-meta">{t('workbench.presetsHint')}</span>
                </span>
              </button>
              <button type="button" role="menuitem" className="wb-add-row" disabled={!hasConversation}
                onClick={() => { setAnchor(null); onOpenChannels() }}>
                <span className="wb-add-row-text">
                  <span className="wb-add-row-title">{t('channel.title')}</span>
                  <span className="wb-add-row-meta">{t('workbench.channelsHint')}</span>
                </span>
              </button>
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
