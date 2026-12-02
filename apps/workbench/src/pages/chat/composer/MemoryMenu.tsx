import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { ChevronLeftIcon, ChevronRightIcon, PlusIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import type { Preset } from '@console/types'
import { usePickerPopover } from './ChatControls'
import type { StagedPreset } from './ChatComposer'

interface MemoryMenuProps {
  onOpen: (scope: 'memory' | 'note') => void
  hasConversation: boolean
  installed?: Preset[]
  staged?: StagedPreset[]
  availablePresets?: Preset[]
  onCommand?: (line: string) => void
  onDropPreset?: (key: string) => void
  onUnstage?: (preset: StagedPreset) => void
  busy?: boolean
  showLabel?: boolean
}

export default function MemoryMenu({ onOpen, hasConversation, installed = [], staged = [], availablePresets = [], onCommand, onDropPreset, onUnstage,
  busy = false, showLabel = false }: MemoryMenuProps) {
  const { t } = useI18n()
  const { open, setOpen, trigger, panel, panelId, anchor, close, onKeyDown } = usePickerPopover()
  const [view, setView] = useState<'main' | 'presets'>('main')
  const [search, setSearch] = useState('')
  const previousView = useRef(view)
  useEffect(() => {
    if (previousView.current === view) return
    previousView.current = view
    const control = panel.current?.querySelector<HTMLElement>('button[aria-pressed="true"]:not(:disabled)')
      ?? panel.current?.querySelector<HTMLElement>('input, button:not(:disabled)')
    control?.focus()
  }, [view, panel])
  const toggle = () => { setView('main'); setSearch(''); setOpen(!open) }
  const pickMemory = (scope: 'memory' | 'note') => { close(); onOpen(scope) }
  const section = view === 'presets' ? t('presets.title') : t('workbench.moreActions')
  const pendingKeys = new Set(staged.map((one) => one.key))
  const available = availablePresets.filter((one) => one.enabled && !installed.some((active) => active.key === one.key) && !pendingKeys.has(one.key)
    && `${one.title} ${one.key}`.toLowerCase().includes(search.trim().toLowerCase()))

  return <>
    <button ref={trigger} type="button" className="wb-add" aria-label={t('workbench.moreActions')} title={t('workbench.moreActions')}
      aria-haspopup="dialog" aria-expanded={open} aria-controls={open ? panelId : undefined} onClick={toggle}
      onKeyDown={(event) => { if (!open && (event.key === 'ArrowDown' || event.key === 'ArrowUp')) { event.preventDefault(); toggle() } }}>
      <PlusIcon size={18} />
      {showLabel ? <span>{t('workbench.moreActions')}</span> : null}
      {staged.length ? <span className="wb-composer-pending-dot" aria-label={t('workbench.presetPending')} /> : null}
    </button>
    {open && anchor ? createPortal(<>
      <button type="button" className="wb-popover-scrim" aria-label={t('common.close')} onClick={close} />
      <div ref={panel} id={panelId} className="wb-popover wb-content-chat wb-composer-menu" style={anchor} role="dialog" aria-modal="true" aria-label={section}
        onKeyDown={onKeyDown}>
        {view === 'main' ? <div className="wb-popover-group">
          {onCommand ? <button type="button" className="wb-popover-row" onClick={() => setView('presets')}>
            <span>{t('presets.title')}</span><span className="wb-popover-row-meta">{installed.length}{staged.length ? ` + ${staged.length}` : ''}</span><ChevronRightIcon size={14} />
          </button> : null}
          <button type="button" className="wb-popover-row" disabled={!hasConversation} onClick={() => pickMemory('note')}>{t('workbench.note')}</button>
          <button type="button" className="wb-popover-row" onClick={() => pickMemory('memory')}>{t('workbench.memory')}</button>
        </div> : <>
          <header className="wb-composer-menu-head"><button type="button" className="wb-popover-row" aria-label={t('common.back')} onClick={() => setView('main')}><ChevronLeftIcon size={16} /></button><span>{section}</span></header>
          {view === 'presets' ? <div className="wb-composer-preset-menu">
            {installed.length ? <div className="wb-popover-group"><div className="wb-popover-group-label">{t('workbench.presetInstalled')}</div>
              {installed.map((one) => <div className="wb-composer-preset-row" key={one.id}><span title={one.key}>{one.title}</span><button type="button" disabled={busy} onClick={() => onDropPreset?.(one.key)} aria-label={`${t('workbench.presetDropHint')} ${one.title}`}>{t('workbench.presetDropHint')}</button></div>)}
            </div> : null}
            {staged.length ? <div className="wb-popover-group"><div className="wb-popover-group-label">{t('workbench.presetPending')}</div>
              {staged.map((one) => <div className="wb-composer-preset-row" key={one.key}><span title={one.key}>{one.title}<small>{t(one.action === 'install' ? 'workbench.presetPendingInstall' : 'workbench.presetPendingDrop')}</small></span>
                <button type="button" disabled={busy} onClick={() => onUnstage?.(one)} aria-label={`${t('common.cancel')} ${one.title}`}>{t('common.cancel')}</button></div>)}
            </div> : null}
            <input aria-label={t('presets.search')} placeholder={t('presets.search')} value={search} onChange={(event) => setSearch(event.target.value)} />
            <div className="wb-popover-group">{available.map((one) => <button type="button" key={one.id} className="wb-popover-row" disabled={busy} onClick={() => onCommand?.(`/${one.key}`)}>
              <span className="wb-popover-row-text"><span>{one.title}</span><span className="wb-popover-row-meta">/{one.key}</span></span><span>{t('workbench.presetInstall')}</span>
            </button>)}{!available.length && !installed.length && !staged.length ? <p className="wb-composer-menu-empty">{t(search ? 'presets.emptyFiltered' : 'presets.emptyTitle')}</p> : null}</div>
          </div> : null}
        </>}
      </div>
    </>, document.body) : null}
  </>
}
