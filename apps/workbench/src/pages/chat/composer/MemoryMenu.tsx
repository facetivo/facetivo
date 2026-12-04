import { createPortal } from 'react-dom'
import { MemoryIcon, MoreIcon, NotePenIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { usePickerPopover } from './ChatControls'

export default function MemoryMenu({ onOpen, hasConversation }: {
  onOpen: (scope: 'memory' | 'note') => void
  hasConversation: boolean
}) {
  const { t } = useI18n()
  const { open, setOpen, trigger, panel, panelId, anchor, close, onKeyDown } = usePickerPopover(13)
  const pick = (scope: 'memory' | 'note') => { close(); onOpen(scope) }
  const label = t('workbench.moreActions')

  return <>
    <button ref={trigger} type="button" className="wb-composer-more" aria-label={label} title={label}
      aria-haspopup="dialog" aria-expanded={open} aria-controls={open ? panelId : undefined} onClick={() => setOpen(!open)}
      onKeyDown={(event) => {
        if (open || (event.key !== 'ArrowDown' && event.key !== 'ArrowUp')) return
        event.preventDefault()
        setOpen(true)
      }}><MoreIcon size={18} /></button>
    {open && anchor ? createPortal(<>
      <button type="button" className="wb-popover-scrim" tabIndex={-1} aria-label={t('common.close')} onClick={close} />
      <div ref={panel} id={panelId} className="wb-popover wb-content-chat wb-composer-menu" style={anchor} role="dialog"
        aria-modal="true" aria-label={label} onKeyDown={onKeyDown}>
        <div className="wb-popover-group wb-composer-menu-actions">
          <button type="button" className="wb-popover-row" disabled={!hasConversation} onClick={() => pick('note')}>
            <NotePenIcon size={16} /><span>{t('workbench.note')}</span>
          </button>
          <button type="button" className="wb-popover-row" onClick={() => pick('memory')}>
            <MemoryIcon size={16} /><span>{t('workbench.memory')}</span>
          </button>
        </div>
      </div>
    </>, document.body) : null}
  </>
}
