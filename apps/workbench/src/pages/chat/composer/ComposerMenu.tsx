import { useState, type ComponentProps, type RefObject } from 'react'
import { createPortal } from 'react-dom'
import { BookOpenIcon, ConnectorIcon, MemoryIcon, MoreIcon, NotePenIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { usePickerPopover } from './ChatControls'
import { HandbookPicker } from './HandbookPicker'

type HandbookOptions = Omit<ComponentProps<typeof HandbookPicker>, 'open' | 'popover'>

export default function ComposerMenu({ onOpenScratchpad, hasConversation, onOpenOutbound, handbook, composer }: {
  onOpenScratchpad: (scope: 'memory' | 'note') => void
  hasConversation: boolean
  onOpenOutbound?: () => void
  handbook: HandbookOptions
  composer: RefObject<HTMLElement | null>
}) {
  const { t } = useI18n()
  const [showHandbook, setShowHandbook] = useState(false)
  const popover = usePickerPopover(showHandbook ? 22 : 14, showHandbook ? composer : undefined)
  const { open, setOpen, trigger, panel, panelId, anchor, close, onKeyDown } = popover
  const runAction = (action: () => void) => { close(); action() }
  const openMenu = () => { setShowHandbook(false); setOpen(true) }
  const label = t('workbench.moreActions')

  return <>
    <button ref={trigger} type="button" className="wb-composer-more" aria-label={label} title={label}
      aria-haspopup="dialog" aria-expanded={open} aria-controls={open ? panelId : undefined} onClick={open ? close : openMenu}
      onKeyDown={(event) => {
        if (open || (event.key !== 'ArrowDown' && event.key !== 'ArrowUp')) return
        event.preventDefault()
        openMenu()
      }}><MoreIcon size={18} /></button>
    {open && !showHandbook && anchor ? createPortal(<>
      <button type="button" className="wb-popover-scrim" tabIndex={-1} aria-label={t('common.close')} onClick={close} />
      <div ref={panel} id={panelId} className="wb-popover wb-content-chat wb-composer-menu" style={anchor} role="dialog"
        aria-modal="true" aria-label={label} onKeyDown={onKeyDown}>
        <div className="wb-popover-group wb-composer-menu-actions">
          <button type="button" className="wb-popover-row" disabled={handbook.disabled} onClick={() => setShowHandbook(true)}>
            <BookOpenIcon size={16} /><span>{t('handbook.title')}</span>
          </button>
          <button type="button" className="wb-popover-row" disabled={!hasConversation} onClick={() => runAction(() => onOpenScratchpad('note'))}>
            <NotePenIcon size={16} /><span>{t('workbench.note')}</span>
          </button>
          <button type="button" className="wb-popover-row" onClick={() => runAction(() => onOpenScratchpad('memory'))}>
            <MemoryIcon size={16} /><span>{t('workbench.memory')}</span>
          </button>
          {onOpenOutbound && <button type="button" className="wb-popover-row" onClick={() => runAction(onOpenOutbound)}>
            <ConnectorIcon size={16} /><span>{t('integrations.outboundChannels')}</span>
          </button>}
        </div>
      </div>
    </>, document.body) : null}
    <HandbookPicker {...handbook} popover={popover} open={open && showHandbook} />
  </>
}
