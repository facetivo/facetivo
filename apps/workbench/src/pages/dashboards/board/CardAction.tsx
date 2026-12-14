import { useLayoutEffect, useRef, useState, type ButtonHTMLAttributes } from 'react'
import { createPortal } from 'react-dom'

/** Titles inside cards and resizable panes must remain readable outside their clipping bounds. */
export function CardAction({ label, children, ...props }: ButtonHTMLAttributes<HTMLButtonElement> & { label: string }) {
  const anchor = useRef<HTMLButtonElement>(null)
  const tip = useRef<HTMLSpanElement>(null)
  const [shown, setShown] = useState(false)
  useLayoutEffect(() => {
    const text = tip.current
    const button = anchor.current
    if (!shown || !text || !button) return
    const hide = () => setShown(false)
    const place = () => {
      const { top, bottom, left, width } = button.getBoundingClientRect()
      const x = left + (width - text.offsetWidth) / 2
      text.style.left = Math.max(8, Math.min(x, window.innerWidth - text.offsetWidth - 8)) + 'px'
      text.style.top = (bottom + text.offsetHeight + 12 > window.innerHeight ? top - text.offsetHeight - 5 : bottom + 5) + 'px'
    }
    const escape = (event: KeyboardEvent) => { if (event.key === 'Escape') hide() }
    place()
    window.addEventListener('scroll', hide, true)
    window.addEventListener('pointerdown', hide, true)
    window.addEventListener('resize', hide)
    window.addEventListener('keydown', escape)
    return () => {
      window.removeEventListener('scroll', hide, true)
      window.removeEventListener('pointerdown', hide, true)
      window.removeEventListener('resize', hide)
      window.removeEventListener('keydown', escape)
    }
  }, [shown, label])
  return <button ref={anchor} className="wb-dashboard-card-act" type="button" aria-label={label} {...props}
    onPointerEnter={(event) => { if (event.pointerType !== 'touch') setShown(true) }}
    onPointerLeave={() => setShown(false)}
    onFocus={(event) => { if (event.target.matches(':focus-visible')) setShown(true) }}
    onBlur={() => setShown(false)}>
    {children}
    {shown && createPortal(<span ref={tip} className="wb-dashboard-tool-hint" role="tooltip">{label}</span>, document.body)}
  </button>
}
