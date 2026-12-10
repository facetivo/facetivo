import { useCallback, useEffect, useId, useRef, useState } from 'react'
import type { CSSProperties, KeyboardEvent, PointerEvent, ReactNode, Ref, RefObject } from 'react'
import { useBeforeUnload, useBlocker, useLocation, useNavigate } from 'react-router-dom'
import type { NavigateOptions } from 'react-router-dom'
import { ChevronLeftIcon, ChevronRightIcon, CloseIcon, PanelLeftIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { useShell } from './Shell'

export interface HeadSlot {
  node: HTMLDivElement | null
  ref: Ref<HTMLDivElement>
}

export function useHeadSlot(): HeadSlot {
  const [node, setNode] = useState<HTMLDivElement | null>(null)
  return { node, ref: setNode }
}

export function usePaneOpen(key: string, initial = window.innerWidth >= 1100): [boolean, (open: boolean) => void] {
  const [open, setOpen] = useState(() => {
    try {
      const saved = window.localStorage.getItem(`wb.pane.${key}`)
      if (saved !== null) return saved === '1'
    } catch {
      // Keep the preference in memory when storage is unavailable.
    }
    return initial
  })
  useEffect(() => {
    try {
      window.localStorage.setItem(`wb.pane.${key}`, open ? '1' : '0')
    } catch {
      // Keep the preference in memory when storage is unavailable.
    }
  }, [key, open])
  return [open, setOpen]
}

export function navigationChangesEditor(current: { pathname: string; search: string }, next: { pathname: string; search: string }) {
  return current.pathname !== next.pathname || current.search !== next.search
}

export function useUnsavedNavigation(dirty: boolean, changesEditor = navigationChangesEditor) {
  const navigate = useNavigate()
  const accepted = useRef(false)
  const blocker = useBlocker(({ currentLocation, nextLocation }) =>
    dirty && !accepted.current && changesEditor(currentLocation, nextLocation))
  useEffect(() => { accepted.current = false }, [dirty])
  useBeforeUnload((event) => {
    if (!dirty) return
    event.preventDefault()
    event.returnValue = ''
  })
  const cancel = () => { if (blocker.state === 'blocked') blocker.reset() }
  const discard = () => { if (blocker.state === 'blocked') blocker.proceed() }
  const afterSave = useCallback((target: string, options?: NavigateOptions) => {
    accepted.current = true
    navigate(target, options)
  }, [navigate])
  return {
    blocker, cancel, discard,
    discardPrompt: { open: blocker.state === 'blocked', onKeepEditing: cancel, onDiscard: discard },
    afterSave,
  }
}

export const PANEL_HANDLE_WIDTH = 8

export function useContainerWidth<T extends HTMLElement>(): { ref: RefObject<T | null>; width: number } {
  const ref = useRef<T>(null)
  const [width, setWidth] = useState(() => window.innerWidth)
  const observed = useRef<{ element: T; observer: ResizeObserver } | null>(null)
  useEffect(() => {
    const element = ref.current
    if (observed.current?.element === element) return
    observed.current?.observer.disconnect()
    observed.current = null
    if (!element) return
    const observer = new ResizeObserver(([entry]) => setWidth(entry.contentRect.width))
    observer.observe(element)
    observed.current = { element, observer }
  })
  useEffect(() => () => {
    observed.current?.observer.disconnect()
    observed.current = null
  }, [])
  return { ref, width }
}

export function usePanelResize({ storageKey, availableWidth, initialWidth = 280, minWidth = 220, maxWidth = 440, contentMinWidth = 480, side = 'left' }: {
  storageKey: string
  availableWidth: number
  initialWidth?: number
  minWidth?: number
  maxWidth?: number
  contentMinWidth?: number
  side?: 'left' | 'right'
}) {
  const read = () => {
    try {
      const stored = Number(localStorage.getItem(storageKey))
      if (stored >= minWidth && stored <= maxWidth) return stored
    } catch { /* Storage may be unavailable. */ }
    return initialWidth
  }
  const [preferences, setPreferences] = useState<Record<string, number>>(() => ({ [storageKey]: read() }))
  const preferred = preferences[storageKey] ?? read()
  const maximum = Math.max(minWidth, Math.min(maxWidth, availableWidth - contentMinWidth - PANEL_HANDLE_WIDTH))
  const columns = Number.parseInt(getComputedStyle(document.documentElement).getPropertyValue('--layout-column-count'), 10)
  const columnWidth = columns > 0 ? window.innerWidth / columns : 0
  const lastColumn = columnWidth ? Math.floor(maximum / columnWidth) * columnWidth : maximum
  const firstColumn = columnWidth ? Math.min(lastColumn, Math.ceil(minWidth / columnWidth) * columnWidth) : minWidth
  const desired = columnWidth ? Math.round(preferred / columnWidth) * columnWidth : preferred
  const width = Math.max(firstColumn, Math.min(desired, lastColumn))
  const [resizing, setResizing] = useState(false)
  const stopRef = useRef<(() => void) | null>(null)
  useEffect(() => {
    try { localStorage.setItem(storageKey, String(preferred)) } catch { /* Keep the in-memory preference. */ }
  }, [storageKey, preferred])
  useEffect(() => () => stopRef.current?.(), [])
  const change = (next: number) => setPreferences((current) => ({ ...current, [storageKey]: Math.max(firstColumn, Math.min(lastColumn, next)) }))
  const onPointerDown = (event: PointerEvent<HTMLDivElement>) => {
    if (event.button !== 0) return
    event.preventDefault()
    stopRef.current?.()
    const start = event.clientX
    const pointerId = event.pointerId
    setResizing(true)
    const move = (next: globalThis.PointerEvent) => {
      if (next.pointerId === pointerId) change(width + (next.clientX - start) * (side === 'right' ? -1 : 1))
    }
    const stop = () => {
      window.removeEventListener('pointermove', move)
      window.removeEventListener('pointerup', stop)
      window.removeEventListener('pointercancel', stop)
      window.removeEventListener('blur', stop)
      stopRef.current = null
      setResizing(false)
    }
    stopRef.current = stop
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', stop)
    window.addEventListener('pointercancel', stop)
    window.addEventListener('blur', stop)
  }
  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    const increment = columnWidth || 16
    const step = event.key === 'ArrowLeft' ? -increment : event.key === 'ArrowRight' ? increment : 0
    if (!step && event.key !== 'Home' && event.key !== 'End') return
    event.preventDefault()
    change(event.key === 'Home' ? firstColumn : event.key === 'End' ? lastColumn : width + step * (side === 'right' ? -1 : 1))
  }
  return { width, minWidth: firstColumn, maxWidth: lastColumn, resizing, onPointerDown, onKeyDown, onDoubleClick: () => change(initialWidth) }
}

export function PanelResize({ resize, label }: { resize: ReturnType<typeof usePanelResize>; label: string }) {
  return <div className="wb-pane-resize wb-pane-divider" role="separator" tabIndex={0} aria-label={label} title={label}
    aria-orientation="vertical" aria-valuemin={resize.minWidth} aria-valuemax={resize.maxWidth} aria-valuenow={Math.round(resize.width)}
    data-resizing={resize.resizing || undefined} onPointerDown={resize.onPointerDown} onKeyDown={resize.onKeyDown} onDoubleClick={resize.onDoubleClick} />
}

type PageHeadVariant = 'page' | 'workspace'

export function PageHead({ variant = 'workspace', toggle, directoryControls, slotRef, slotHidden = false, action, children }: {
  variant?: PageHeadVariant
  toggle?: ReactNode
  /** Controls aligned above an open directory in a split view. */
  directoryControls?: ReactNode
  slotRef?: Ref<HTMLDivElement>
  slotHidden?: boolean
  action?: ReactNode
  children?: ReactNode
}) {
  return (
    <div className="wb-main-head" data-variant={variant}>
      {directoryControls ? <div className="wb-directory-commands">{directoryControls}</div> : toggle}
      <div className="wb-main-slot" ref={slotRef} hidden={slotHidden} inert={slotHidden} style={slotHidden ? { display: 'none' } : undefined}>{children}</div>
      {action}
    </div>
  )
}

export interface WorkPaneProps {
  label: string
  listHref: string
  detailSelected?: boolean
  /** Use the directory as the main view of the collection index. */
  directoryIndex?: boolean
  onShowList?: () => void
  detailBack?: { label: string; onClick: () => void }
  className?: string
  open: boolean
  onOpenChange: (open: boolean) => void
  panel?: ReactNode
  head?: ReactNode
  headVariant?: PageHeadVariant
  headSlot?: HeadSlot
  /** Keep the title over the detail pane whenever a split view is visible. */
  alignDetailHead?: boolean
  /** What the page does to the whole of itself: saving, settings, the rest of it. */
  action?: ReactNode
  /** Collection-wide actions available on the index and while its directory is visible. */
  listAction?: ReactNode
  children: ReactNode
  /** A side pane alongside both the page head and body. */
  auxiliary?: ReactNode
  expanded?: boolean
}

export function paneVisibility(phone: boolean, detailSelected: boolean, open: boolean) {
  return {
    list: phone ? !detailSelected : open,
    detail: !phone || detailSelected,
    switch: !phone || detailSelected,
  }
}

/** Transfer focus when navigating between compact views. Leave initial load and resizing to the browser. */
export function usePaneNavigationFocus(pathname: string, list: boolean, compact: boolean, target: RefObject<HTMLElement | null>) {
  const previous = useRef({ pathname, list })
  useEffect(() => {
    const changed = previous.current.pathname !== pathname || previous.current.list !== list
    previous.current = { pathname, list }
    if (changed && compact) target.current?.focus({ preventScroll: true })
  }, [pathname, list, compact, target])
}

export function WorkPane({
  label, listHref, detailSelected: selected, directoryIndex, onShowList, detailBack, className,
  open, onOpenChange, panel, head, headVariant, headSlot, alignDetailHead, action, listAction, children, auxiliary, expanded = false,
}: WorkPaneProps) {
  const { phone } = useShell()
  const { t } = useI18n()
  const location = useLocation()
  const { pathname } = location
  const navigate = useNavigate()
  const panelId = useId()
  const { ref: mainRef, width } = useContainerWidth<HTMLElement>()
  const panelRef = useRef<HTMLElement>(null)
  const detailRef = useRef<HTMLDivElement>(null)
  const switchRef = useRef<HTMLButtonElement>(null)
  const compact = phone || width < 720
  const detailSelected = selected ?? pathname.replace(/\/+$/, '') !== listHref.replace(/\/+$/, '')
  const directory = directoryIndex && !detailSelected
  const requestedList = location.state?.workPaneList === listHref
  const listSelected = compact && detailSelected && requestedList && !detailBack
  const visible = panel == null ? { list: false, detail: true, switch: false } : paneVisibility(compact || Boolean(directory), detailSelected && !listSelected, open)
  const showListAction = !expanded && (!detailSelected || visible.list)
  const panelResize = usePanelResize({ storageKey: `wb.pane.width:${listHref.replace(/^\/s\/[^/]+/, '')}`, availableWidth: width })

  const collectionAction = showListAction && listAction ? <div className="wb-main-list-actions">{listAction}</div> : null
  const splitCommands = visible.list && detailSelected && !compact && !auxiliary && (alignDetailHead || width - panelResize.width >= 640)

  usePaneNavigationFocus(pathname, !detailSelected || listSelected, compact, visible.detail ? detailRef : panelRef)

  const revealList = () => {
    if (!compact) onOpenChange(!open)
    else if (detailSelected && !auxiliary) navigate(pathname + location.search + location.hash, {
      state: { ...location.state, workPaneList: listSelected ? undefined : listHref },
    })
    else if (onShowList) onShowList()
    else navigate(listHref)
  }
  const switchLabel = compact ? t(listSelected ? 'workbench.layout.backToContent' : 'workbench.layout.backToList', { name: label }) : t(open ? 'workbench.layout.hideList' : 'workbench.layout.showList', { name: label })
  const paneSwitch = detailBack ? <button type="button" className="wb-pane-switch" aria-label={detailBack.label}
    title={detailBack.label} onClick={detailBack.onClick}><ChevronLeftIcon size={17} /></button> : visible.switch || listSelected ? <>
    <button ref={switchRef} type="button" className="wb-pane-switch" aria-label={switchLabel} title={switchLabel}
      aria-expanded={compact ? undefined : open} aria-controls={panelId} onClick={revealList}>
      {compact ? (listSelected ? <ChevronRightIcon size={17} /> : <ChevronLeftIcon size={17} />) : <PanelLeftIcon size={17} />}
    </button>
    {listSelected ? <h1 className="wb-page-title">{label}</h1> : null}
  </> : null

  return (
    <main ref={mainRef} className={`wb-main${className ? ` ${className}` : ''}`} data-pane={visible.list ? 'open' : 'closed'} data-compact={compact || undefined} data-expanded={expanded || undefined} data-resizing={panelResize.resizing || undefined} data-list-view={compact && !visible.detail || undefined}
      data-directory-index={directory || undefined}
      style={{ '--pane-width': `${panelResize.width}px` } as CSSProperties}>
      <PageHead
        variant={directory || listSelected ? 'page' : headVariant}
        directoryControls={splitCommands ? <>{paneSwitch}{collectionAction}</> : undefined}
        toggle={paneSwitch}
        action={<>
          {splitCommands ? null : collectionAction}
          {listSelected ? null : action}
        </>}
        slotRef={headSlot?.ref}
        slotHidden={listSelected}
      >
        {head}
      </PageHead>
      <div className="wb-main-body">
        {panel != null ? <aside id={panelId} ref={panelRef} tabIndex={-1} className={`wb-pane${expanded || compact && !visible.list ? ' wb-step-aside' : ''}`} aria-label={label} inert={expanded || !visible.list}>
          <div className="wb-pane-inner">{panel}</div>
        </aside> : null}
        {!directory && !compact && visible.list && !expanded ? <PanelResize resize={panelResize} label={label} /> : null}
        {directory ? null : <div ref={detailRef} tabIndex={-1} className={`wb-view${expanded || compact && !visible.detail ? ' wb-step-aside' : ''}`} inert={expanded || !visible.detail}>{children}</div>}
      </div>
      {auxiliary}
    </main>
  )
}

export function PanelSearch({ value, onChange, placeholder, label, icon, inputRef }: {
  value: string
  onChange: (value: string) => void
  placeholder: string
  label?: string
  inputRef?: RefObject<HTMLInputElement | null>
  icon: ReactNode
}) {
  const { t } = useI18n()
  const fallbackRef = useRef<HTMLInputElement>(null)
  const ref = inputRef ?? fallbackRef
  return (
    <div className="wb-pane-search">
      {icon}
      <input ref={ref} value={value} placeholder={placeholder} aria-label={label ?? placeholder}
        onKeyDown={(event) => { if (event.key === 'Escape' && value) { event.stopPropagation(); onChange('') } }}
        onChange={(event) => onChange(event.target.value)} />
      {value ? <button className="wb-search-clear" type="button" aria-label={t('common.clear')} onClick={() => { onChange(''); ref.current?.focus() }}><CloseIcon size={12} /></button> : null}
    </div>
  )
}
