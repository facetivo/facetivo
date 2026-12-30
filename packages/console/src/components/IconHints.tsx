import { createContext, useContext, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'

const Hints = createContext(false)

export function useIconHint(label: string, hint = label) {
  return useContext(Hints) ? { 'data-icon-hint': hint } : { title: label }
}

/** A single hint for the active tool, including tools rendered through dialog portals. */
export function IconHints({ children }: { children: ReactNode }) {
  const [target, setTarget] = useState<HTMLElement | null>(null)
  const hint = useRef<HTMLSpanElement>(null)
  useEffect(() => {
    let timer: number | undefined
    let current: HTMLElement | null = null
    let visible = false
    let lastHide = -Infinity
    const hide = () => {
      if (!current) return
      window.clearTimeout(timer)
      if (visible) lastHide = performance.now()
      visible = false
      current = null
      setTarget(null)
    }
    const buttonOf = (event: Event) => event.target instanceof Element
      ? event.target.closest<HTMLElement>('[data-icon-hint]') : null
    const enter = (event: PointerEvent | FocusEvent) => {
      const button = buttonOf(event)
      const keyboard = event.type === 'focusin'
      if (button === current && !keyboard) return
      hide()
      if (!button || button.matches(':disabled') || button.getAttribute('aria-expanded') === 'true') return
      if (keyboard && !button.matches(':focus-visible')) return
      if ('pointerType' in event && event.pointerType === 'touch') return
      current = button
      const show = () => {
        if (!button.isConnected || button.matches(':disabled, [aria-expanded="true"]')) return
        visible = true
        setTarget(button)
      }
      if (keyboard || performance.now() - lastHide < 300) show()
      else timer = window.setTimeout(show, 350)
    }
    const leave = (event: PointerEvent | FocusEvent) => {
      if (current && buttonOf(event) === current &&
        !(event.relatedTarget instanceof Node && current.contains(event.relatedTarget))) hide()
    }
    const abort = new AbortController()
    const options = { signal: abort.signal, capture: true }
    document.addEventListener('pointerover', enter, options)
    document.addEventListener('pointerout', leave, options)
    document.addEventListener('focusin', enter, options)
    document.addEventListener('focusout', leave, options)
    document.addEventListener('pointerdown', hide, options)
    document.addEventListener('click', hide, options)
    document.addEventListener('keydown', hide, options)
    window.addEventListener('scroll', hide, options)
    window.addEventListener('resize', hide, options)
    window.addEventListener('blur', hide, options)
    return () => {
      window.clearTimeout(timer)
      abort.abort()
    }
  }, [])

  useLayoutEffect(() => {
    const tip = hint.current
    if (!target || !tip) return
    const { top, bottom, left, width } = target.getBoundingClientRect()
    // Keep all adjacent destinations visible when travelling down the icon rail.
    const rail = target.closest<HTMLElement>('[data-nav-collapsed]')
    const x = rail ? rail.getBoundingClientRect().right + 6 : left + (width - tip.offsetWidth) / 2
    const y = rail ? (top + bottom - tip.offsetHeight) / 2
      : bottom + tip.offsetHeight + 14 > window.innerHeight ? top - tip.offsetHeight - 6 : bottom + 6
    tip.style.left = Math.max(8, Math.min(x, window.innerWidth - tip.offsetWidth - 8)) + 'px'
    tip.style.top = Math.max(8, Math.min(y, window.innerHeight - tip.offsetHeight - 8)) + 'px'
    // A filtered row can disappear without a pointerout or blur event.
    if (typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(() => {
      if (!target.isConnected || !target.getClientRects().length) setTarget(null)
    })
    observer.observe(target)
    return () => observer.disconnect()
  }, [target])

  return <Hints.Provider value>
    {children}
    {target && createPortal(<span ref={hint} role="tooltip" className="icon-hint">
      {target.dataset.iconHint}
    </span>, document.body)}
  </Hints.Provider>
}
