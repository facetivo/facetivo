import { useCallback, useLayoutEffect, useRef, useState } from 'react'
import { useLocation } from 'react-router-dom'

// Tie the open drawer to the current history entry. A same-page link changes
// the key, while a modified click or a blocked navigation leaves it in place.
export function useNavigationDrawer(mobile: boolean, contentId: string) {
  const { key } = useLocation()
  const [entry, setEntry] = useState<string | null>(null)
  const navRef = useRef<HTMLElement>(null)
  const triggerRef = useRef<HTMLButtonElement>(null)
  const open = mobile && entry === key
  const openDrawer = useCallback(() => setEntry(key), [key])
  const closeDrawer = useCallback(() => setEntry(null), [])
  const previous = useRef<string | null>(null)

  useLayoutEffect(() => {
    if (mobile && !open) return
    const list = navRef.current?.querySelector('nav')
    const current = list?.querySelector<HTMLElement>('a[aria-current="page"]')
    if (!list || !current) return
    // A deep link may land below the fold. Scroll only the destination list,
    // leaving focus on the drawer's close button and the page underneath alone.
    const bounds = list.getBoundingClientRect()
    const row = current.getBoundingClientRect()
    if (row.top < bounds.top) list.scrollTop += row.top - bounds.top
    else if (row.bottom > bounds.bottom) list.scrollTop += row.bottom - bounds.bottom
  }, [open, key, mobile])

  useLayoutEffect(() => {
    const nav = navRef.current
    const before = previous.current
    previous.current = open ? key : null
    if (!open) {
      if (before === null) return
      closeDrawer()
      if (!mobile) {
        // Widening removes the close button but leaves the same links visible.
        if (document.activeElement === document.body) {
          const link = nav?.querySelector<HTMLElement>('a[aria-current="page"]') ?? nav?.querySelector<HTMLElement>('a[href]')
          link?.focus({ preventScroll: true })
        }
        return
      }
      // Respect focus already placed by the new page (e.g. its editor).
      if (before !== key && document.activeElement !== document.body && !nav?.contains(document.activeElement)) return
      const target = before === key ? triggerRef.current : document.getElementById(contentId)
      target?.focus({ preventScroll: true })
      return
    }
    const close = nav?.querySelector<HTMLElement>('button:not(:disabled)')
    close?.focus({ preventScroll: true })
    const onKey = (event: KeyboardEvent) => {
      if (event.defaultPrevented || event.isComposing || !nav?.contains(document.activeElement)) return
      if (event.key === 'Escape') {
        event.preventDefault()
        closeDrawer()
      } else if (event.key === 'Tab') {
        const links = nav.querySelectorAll<HTMLAnchorElement>('a[href]')
        const last = links[links.length - 1] ?? close
        if (document.activeElement !== (event.shiftKey ? close : last)) return
        event.preventDefault()
        const next = event.shiftKey ? last : close
        next?.focus()
      }
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [open, key, mobile, contentId, closeDrawer])

  return { navRef, triggerRef, open, openDrawer, closeDrawer }
}
