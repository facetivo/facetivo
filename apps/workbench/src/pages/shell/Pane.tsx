import { useEffect, useId, useRef, useState } from 'react'
import type { ReactNode, Ref } from 'react'
import { useBeforeUnload, useBlocker, useLocation, useNavigate } from 'react-router-dom'
import type { NavigateOptions } from 'react-router-dom'
import { PanelLeftIcon } from '@console/components/icons'
import { Button, Modal } from '@console/components/ui'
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

export function useUnsavedNavigation(dirty: boolean) {
  const navigate = useNavigate()
  const accepted = useRef(false)
  const blocker = useBlocker(({ currentLocation, nextLocation }) =>
    dirty && !accepted.current && navigationChangesEditor(currentLocation, nextLocation))
  useEffect(() => { accepted.current = false }, [dirty])
  useBeforeUnload((event) => {
    if (!dirty) return
    event.preventDefault()
    event.returnValue = ''
  })
  return {
    blocker,
    afterSave: (target: string, options?: NavigateOptions) => {
      accepted.current = true
      navigate(target, options)
    },
    cancel: () => { if (blocker.state === 'blocked') blocker.reset() },
    discard: () => { if (blocker.state === 'blocked') blocker.proceed() },
  }
}

export function PageHead({ toggle, slotRef, action, children }: {
  toggle?: ReactNode
  slotRef?: Ref<HTMLDivElement>
  action?: ReactNode
  children?: ReactNode
}) {
  return (
    <div className="wb-main-head">
      {toggle}
      <div className="wb-main-slot" ref={slotRef}>{children}</div>
      {action}
    </div>
  )
}

export interface WorkPaneProps {
  label: string
  listHref: string
  detailSelected?: boolean
  onShowList?: () => void
  className?: string
  open: boolean
  onOpenChange: (open: boolean) => void
  panel: ReactNode
  head?: ReactNode
  headSlot?: HeadSlot
  /** What the page does to the whole of itself: saving, settings, the rest of it. */
  action?: ReactNode
  children: ReactNode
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

export function WorkPane({
  label, listHref, detailSelected: selected, onShowList, className,
  open, onOpenChange, panel, head, headSlot, action, children, auxiliary, expanded = false,
}: WorkPaneProps) {
  const { phone } = useShell()
  const { pathname } = useLocation()
  const navigate = useNavigate()
  const panelId = useId()
  const mainRef = useRef<HTMLElement>(null)
  const panelRef = useRef<HTMLElement>(null)
  const detailRef = useRef<HTMLDivElement>(null)
  const [width, setWidth] = useState(() => typeof window === 'undefined' ? 1200 : window.innerWidth)
  useEffect(() => {
    if (!mainRef.current) return
    const observer = new ResizeObserver(([entry]) => setWidth(entry.contentRect.width))
    observer.observe(mainRef.current)
    return () => observer.disconnect()
  }, [])
  const compact = phone || width < 720
  const detailSelected = selected ?? pathname.replace(/\/+$/, '') !== listHref.replace(/\/+$/, '')
  const visible = paneVisibility(compact, detailSelected, open)

  useEffect(() => {
    if (!compact) return
    const target = detailSelected ? detailRef.current : panelRef.current
    target?.focus({ preventScroll: true })
  }, [compact, pathname, detailSelected])

  const revealList = () => {
    if (!compact) onOpenChange(!open)
    else if (onShowList) onShowList()
    else navigate(listHref)
  }

  return (
    <main ref={mainRef} className={`wb-main${className ? ` ${className}` : ''}`} data-pane={visible.list ? 'open' : 'closed'} data-compact={compact || undefined} data-expanded={expanded || undefined} data-list-view={compact && !detailSelected || undefined}>
      <PageHead
        action={action}
        slotRef={headSlot?.ref}
        toggle={visible.switch ? (
          <button type="button" className="wb-pane-switch" aria-label={label} title={label}
            aria-expanded={compact ? undefined : open} aria-controls={compact ? undefined : panelId}
            onClick={revealList}>
            <PanelLeftIcon size={17} />
          </button>
        ) : null}
      >
        {head}
      </PageHead>
      <div className="wb-main-body">
        <aside id={panelId} ref={panelRef} tabIndex={-1} className={`wb-pane${expanded || compact && !visible.list ? ' wb-step-aside' : ''}`} aria-label={label} inert={expanded || !visible.list}>
          <div className="wb-pane-inner">{panel}</div>
        </aside>
        <div ref={detailRef} tabIndex={-1} className={`wb-view${expanded || compact && !visible.detail ? ' wb-step-aside' : ''}`} inert={expanded || !visible.detail}>{children}</div>
        {auxiliary}
      </div>
    </main>
  )
}

export function UnsavedDialog({ navigation }: { navigation: ReturnType<typeof useUnsavedNavigation> }) {
  const { t } = useI18n()
  return <Modal open={navigation.blocker.state === 'blocked'} onClose={navigation.cancel} title={t('agents.unsavedTitle')} size="sm"
    footer={<><Button onClick={navigation.cancel}>{t('agents.keepEditing')}</Button><Button variant="danger" onClick={navigation.discard}>{t('agents.discard')}</Button></>}>
    <p>{t('agents.unsaved')}</p>
  </Modal>
}

export function PanelBar({ label, count, action }: {
  label: string
  count?: number
  action?: ReactNode
}) {
  return (
    <div className="wb-pane-bar">
      <span className="wb-pane-label">{label}</span>
      {count ? <span className="wb-pane-count">{count}</span> : null}
      {action ? <span className="wb-pane-action">{action}</span> : null}
    </div>
  )
}

export function PanelSearch({ value, onChange, placeholder, icon }: {
  value: string
  onChange: (value: string) => void
  placeholder: string
  icon: ReactNode
}) {
  return (
    <label className="wb-pane-search">
      {icon}
      <input value={value} placeholder={placeholder} aria-label={placeholder}
        onChange={(event) => onChange(event.target.value)} />
    </label>
  )
}
