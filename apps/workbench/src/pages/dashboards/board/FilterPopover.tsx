import { useLayoutEffect, useRef, type ReactNode, type RefObject } from 'react'
import { createPortal } from 'react-dom'
import { useLayer } from '@console/components/ui'
import './filter-popover.css'

export function FilterPopover({ id, anchor, label, onClose, children, calendar }: {
  id: string
  anchor: RefObject<HTMLButtonElement | null>
  label: string
  onClose: () => void
  children: ReactNode
  calendar?: boolean
}) {
  const root = useRef<HTMLDivElement>(null)
  const dismiss = useRef(onClose)
  dismiss.current = onClose
  const close = () => { anchor.current?.focus({ preventScroll: true }); onClose() }
  useLayer({ open: true, rootRef: root, onClose: close, restoreFocus: false })
  useLayoutEffect(() => {
    const popup = root.current
    const button = anchor.current
    if (!popup || !button) return
    const viewport = window.visualViewport
    const place = () => {
      const box = button.getBoundingClientRect()
      const inset = 8
      const gap = 6
      const x = viewport?.offsetLeft ?? 0
      const y = viewport?.offsetTop ?? 0
      const right = x + (viewport?.width ?? window.innerWidth) - inset
      const bottom = y + (viewport?.height ?? window.innerHeight) - inset
      if (box.bottom < y || box.top > bottom + inset || box.right < x || box.left > right + inset) {
        dismiss.current()
        return
      }
      const below = Math.max(0, bottom - box.bottom - gap)
      const above = Math.max(0, box.top - gap - y - inset)
      const over = Math.min(above, popup.scrollHeight) > below
      popup.style.maxWidth = `${right - x - inset}px`
      popup.style.maxHeight = `${over ? above : below}px`
      const { width, height } = popup.getBoundingClientRect()
      popup.style.left = `${Math.max(x + inset, Math.min(box.left, right - width))}px`
      popup.style.top = `${over ? box.top - gap - height : box.bottom + gap}px`
    }
    const outside = (event: PointerEvent | FocusEvent) => {
      const target = event.target
      if (target instanceof Node && !button.contains(target) && !popup.contains(target)) dismiss.current()
    }
    place()
    ;(popup.querySelector<HTMLElement>('[data-autofocus]') ?? popup.querySelector<HTMLElement>('input[type="checkbox"]') ?? popup).focus({ preventScroll: true })
    const resize = new ResizeObserver(place)
    resize.observe(popup)
    resize.observe(button)
    document.addEventListener('pointerdown', outside)
    document.addEventListener('focusin', outside)
    window.addEventListener('scroll', place, true)
    window.addEventListener('resize', place)
    viewport?.addEventListener('scroll', place)
    viewport?.addEventListener('resize', place)
    return () => {
      resize.disconnect()
      document.removeEventListener('pointerdown', outside)
      document.removeEventListener('focusin', outside)
      window.removeEventListener('scroll', place, true)
      window.removeEventListener('resize', place)
      viewport?.removeEventListener('scroll', place)
      viewport?.removeEventListener('resize', place)
    }
  }, [anchor])

  return createPortal(<div id={id} ref={root} className="menu-panel menu-panel-floating wb-dashboard-dimension-popover"
    role="dialog" aria-label={label} data-calendar={calendar || undefined} tabIndex={-1}
    onKeyDown={(event) => {
      if (event.key !== 'Tab') return
      const items = event.currentTarget.querySelectorAll<HTMLElement>('button:not(:disabled), input:not(:disabled), select:not(:disabled)')
      if (event.target === (event.shiftKey ? items[0] : items[items.length - 1])) close()
    }}>
    {children}
  </div>, document.body)
}
