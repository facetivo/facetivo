import { useEffect, useState } from 'react'
import type { ReactNode, Ref } from 'react'
import { useLocation } from 'react-router-dom'
import { MenuIcon, PanelLeftIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { useShell } from './Shell'

/**
 * A page's frame: one title row across the top, and under it the page's list and the page's work
 * side by side.
 *
 * The list belongs to the page, not to the shell. It opens from the left end of the title row — the
 * row the page already has — so a list is a thing you pull over your work for a moment, not a fourth
 * column of chrome standing there all day. Nothing is drawn over anything on a wide screen: the list
 * takes width and the work reflows beside it.
 */
export interface HeadSlot {
  /** The node the title row hands out, once it is on the page. */
  node: HTMLDivElement | null
  ref: Ref<HTMLDivElement>
}

/** A page whose title lives in the editor above it (a document, an agent) writes into this. */
export function useHeadSlot(): HeadSlot {
  const [node, setNode] = useState<HTMLDivElement | null>(null)
  return { node, ref: setNode }
}

/**
 * Whether a page's list is showing. Opened by default where there is room for two columns, and
 * remembered per section afterwards: which half of the page somebody works in is a habit, not a
 * per-visit decision.
 */
export function usePaneOpen(key: string, initial = window.innerWidth >= 1100): [boolean, (open: boolean) => void] {
  const [open, setOpen] = useState(() => {
    // A phone has no "beside": the list lies over the work there, so it never arrives already open,
    // whatever this person left open on a wider screen.
    if (window.innerWidth < 768) return false
    const saved = window.localStorage.getItem(`wb.pane.${key}`)
    if (saved !== null) return saved === '1'
    return initial
  })
  useEffect(() => {
    window.localStorage.setItem(`wb.pane.${key}`, open ? '1' : '0')
  }, [key, open])
  return [open, setOpen]
}

/** The title row: a switch at its left, then whatever the page calls itself. */
export function PageHead({
  toggle,
  slotRef,
  children,
}: {
  toggle?: ReactNode
  slotRef?: Ref<HTMLDivElement>
  children?: ReactNode
}) {
  const { t } = useI18n()
  const { phone, railHidden, showRail } = useShell()
  return (
    <div className="wb-main-head">
      {/* The way back to the rail once a phone has put it away: the rail's own switch goes with it,
          so this row is the only place left that can bring it back. */}
      {phone && railHidden ? (
        <button
          type="button"
          className="wb-pane-switch"
          aria-label={t('nav.expandSidebar')}
          title={t('nav.expandSidebar')}
          onClick={showRail}
        >
          <MenuIcon size={17} />
        </button>
      ) : null}
      {toggle}
      <div className="wb-main-slot" ref={slotRef}>
        {children}
      </div>
    </div>
  )
}

export function WorkPane({
  label,
  open,
  onOpenChange,
  panel,
  head,
  headSlot,
  children,
}: {
  /** What the list is, in the words the section uses for it. */
  label: string
  open: boolean
  onOpenChange: (open: boolean) => void
  /** The list. It stays mounted while closed, so what it scrolled to is still there on the way back. */
  panel: ReactNode
  /** A title row for a page that has nothing selected; the editor replaces it once it is on. */
  head?: ReactNode
  headSlot?: HeadSlot
  children: ReactNode
}) {
  const { phone } = useShell()
  const { pathname } = useLocation()
  // Walking into what the list opened is done: on a phone the list would be lying on top of it.
  useEffect(() => {
    if (phone && open) onOpenChange(false)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [pathname, phone])

  return (
    <main className="wb-main" data-pane={open ? 'open' : 'closed'}>
      <PageHead
        slotRef={headSlot?.ref}
        toggle={
          <button
            type="button"
            className="wb-pane-switch"
            aria-label={label}
            aria-expanded={open}
            aria-controls="wb-pane"
            title={label}
            onClick={() => onOpenChange(!open)}
          >
            <PanelLeftIcon size={17} />
          </button>
        }
      >
        {head}
      </PageHead>
      <div className="wb-main-body">
        <aside id="wb-pane" className="wb-pane" aria-label={label} inert={!open}>
          <div className="wb-pane-inner">{panel}</div>
        </aside>
        {open ? (
          <button
            type="button"
            className="wb-pane-scrim"
            aria-label={label}
            onClick={() => onOpenChange(false)}
          />
        ) : null}
        <div className="wb-view">{children}</div>
      </div>
    </main>
  )
}

/**
 * What the list is, and the one thing that can be done to all of it. Not a header band: the page has
 * the only band on the screen, and a second one three pixels below it would be a second header.
 */
export function PanelBar({
  label,
  count,
  action,
}: {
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

/** The field a list may have, drawn as part of the list rather than as a boxed control over it. */
export function PanelSearch({
  value,
  onChange,
  placeholder,
  icon,
}: {
  value: string
  onChange: (value: string) => void
  placeholder: string
  icon: ReactNode
}) {
  return (
    <label className="wb-pane-search">
      {icon}
      <input
        value={value}
        placeholder={placeholder}
        aria-label={placeholder}
        onChange={(event) => onChange(event.target.value)}
      />
    </label>
  )
}
