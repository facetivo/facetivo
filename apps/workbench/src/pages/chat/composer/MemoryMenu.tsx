import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { ChevronLeftIcon, ChevronRightIcon, MemoryIcon, MoreIcon, NotePenIcon, SearchIcon, SparklesIcon } from '@console/components/icons'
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
}

export default function MemoryMenu({ onOpen, hasConversation, installed = [], staged = [], availablePresets = [], onCommand, onDropPreset, onUnstage,
  busy = false }: MemoryMenuProps) {
  const { t } = useI18n()
  const [view, setView] = useState<'main' | 'presets'>('main')
  const { open, setOpen, trigger, panel, panelId, anchor, close, onKeyDown } = usePickerPopover(view === 'presets' ? 20 : 13)
  const [search, setSearch] = useState('')
  const presetsButton = useRef<HTMLButtonElement>(null)
  const searchInput = useRef<HTMLInputElement>(null)
  useEffect(() => {
    if (view === 'presets') searchInput.current?.focus()
    else presetsButton.current?.focus()
  }, [view])
  const toggle = () => { setView('main'); setSearch(''); setOpen(!open) }
  const pickMemory = (scope: 'memory' | 'note') => { close(); onOpen(scope) }
  const section = view === 'presets' ? t('presets.title') : t('workbench.moreActions')
  const query = search.trim().toLowerCase()
  const pendingKeys = new Set(staged.map((one) => one.key))
  const available = availablePresets.filter((one) => one.enabled && !installed.some((active) => active.key === one.key) && !pendingKeys.has(one.key)
    && `${one.title} ${one.key}`.toLowerCase().includes(query))

  return <>
    <button ref={trigger} type="button" className="wb-composer-more" aria-label={t('workbench.moreActions')} title={t('workbench.moreActions')}
      aria-describedby={staged.length ? `${panelId}-pending` : undefined}
      aria-haspopup="dialog" aria-expanded={open} aria-controls={open ? panelId : undefined} onClick={toggle}
      onKeyDown={(event) => { if (!open && (event.key === 'ArrowDown' || event.key === 'ArrowUp')) { event.preventDefault(); toggle() } }}>
      <MoreIcon size={18} />
      {staged.length ? <span className="wb-composer-pending-dot"><span id={`${panelId}-pending`} className="wb-visually-hidden">{t('workbench.presetPending')}</span></span> : null}
    </button>
    {open && anchor ? createPortal(<>
      <button type="button" className="wb-popover-scrim" aria-label={t('common.close')} onClick={close} />
      <div ref={panel} id={panelId} className="wb-popover wb-content-chat wb-composer-menu" style={anchor} role="dialog" aria-modal="true" aria-label={section}
        onKeyDown={onKeyDown}>
        {view === 'main' ? <div className="wb-popover-group wb-composer-menu-actions">
          {onCommand ? <button ref={presetsButton} type="button" className="wb-popover-row" onClick={() => setView('presets')}>
            <SparklesIcon size={16} /><span>{t('presets.title')}</span><ChevronRightIcon size={14} />
          </button> : null}
          <button type="button" className="wb-popover-row" disabled={!hasConversation} onClick={() => pickMemory('note')}>
            <NotePenIcon size={16} /><span>{t('workbench.note')}</span>
          </button>
          <button type="button" className="wb-popover-row" onClick={() => pickMemory('memory')}>
            <MemoryIcon size={16} /><span>{t('workbench.memory')}</span>
          </button>
        </div> : <>
          <header className="wb-composer-menu-head">
            <button type="button" className="wb-popover-row" aria-label={t('common.back')} title={t('common.back')} onClick={() => setView('main')}><ChevronLeftIcon size={16} /></button>
            <strong>{section}</strong>
          </header>
          <label className="wb-composer-preset-search">
            <SearchIcon size={16} />
            <input ref={searchInput} aria-label={t('presets.search')} placeholder={t('presets.search')} value={search} onChange={(event) => setSearch(event.target.value)} />
          </label>
          <div className="wb-composer-preset-menu">
            {installed.length ? <div className="wb-popover-group">
              <div className="wb-popover-group-label">{t('workbench.presetInstalled')}</div>
              {installed.map((one) => <div className="wb-composer-preset-row" key={one.id}>
                <span className="wb-popover-row-title" title={`${one.title} · /${one.key}`}>{one.title}</span>
                <button type="button" className="wb-popover-row" disabled={busy} onClick={() => onDropPreset?.(one.key)}
                  aria-label={`${t('workbench.presetDropHint')} ${one.title}`}>{t('workbench.presetDropHint')}</button>
              </div>)}
            </div> : null}
            {staged.length ? <div className="wb-popover-group">
              <div className="wb-popover-group-label">{t('workbench.presetPending')}</div>
              {staged.map((one) => {
                const status = t(one.action === 'install' ? 'workbench.presetPendingInstall' : 'workbench.presetPendingDrop')
                return <div className="wb-composer-preset-row" key={one.key}>
                  <span className="wb-popover-row-title" title={one.title}>{one.title}</span>
                  <span className="wb-composer-preset-status" title={status}>{status}</span>
                  <button type="button" className="wb-popover-row" disabled={busy} onClick={() => onUnstage?.(one)}
                    aria-label={`${t('common.cancel')} ${one.title}`}>{t('common.cancel')}</button>
                </div>
              })}
            </div> : null}
            <div className="wb-popover-group">
              {available.map((one) => <button type="button" key={one.id} className="wb-popover-row wb-composer-preset-row" disabled={busy}
                onClick={() => onCommand?.(`/${one.key}`)} title={`${one.title} · /${one.key}`}>
                <span className="wb-popover-row-title">{one.title}</span><span className="wb-composer-preset-install">{t('workbench.presetInstall')}</span>
              </button>)}
              {!available.length && (query || !installed.length && !staged.length) ? <p className="wb-composer-menu-empty">
                {t(query ? 'presets.emptyFiltered' : 'presets.emptyTitle')}
              </p> : null}
            </div>
          </div>
        </>}
      </div>
    </>, document.body) : null}
  </>
}
