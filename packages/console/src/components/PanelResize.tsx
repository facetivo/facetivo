import { useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import type { KeyboardEvent, PointerEvent, RefObject } from 'react'
import './panel-resize.css'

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
    if (!element || typeof ResizeObserver === 'undefined') return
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

function subscribeViewport(resize: () => void) {
  window.addEventListener('resize', resize)
  return () => window.removeEventListener('resize', resize)
}

const viewportWidth = () => window.innerWidth

export function useLayoutColumn() {
  const viewport = useSyncExternalStore(subscribeViewport, viewportWidth)
  return useMemo(() => {
    const columns = Number.parseInt(getComputedStyle(document.documentElement).getPropertyValue('--layout-column-count'), 10)
    return columns > 0 ? viewport / columns : 0
  }, [viewport])
}

// Keep the user's choice separate from the space available right now. Closing a
// neighbouring panel or widening the window restores the preferred size.
export function usePanelSize(storageKey: string | undefined, initial: number, min: number, max: number) {
  const saved = useMemo(() => {
    if (!storageKey) return null
    try {
      const stored = Number(localStorage.getItem(storageKey))
      if (stored >= min && stored <= max) return stored
    } catch { /* Storage may be unavailable. */ }
    return null
  }, [storageKey, min, max])
  const key = storageKey ?? ''
  const [sizes, setSizes] = useState<Record<string, number | null>>({})
  const size = sizes[key]
  useEffect(() => {
    if (!storageKey || size === undefined) return
    try {
      if (size === null) localStorage.removeItem(storageKey)
      else localStorage.setItem(storageKey, String(size))
    } catch { /* Keep the in-memory preference. */ }
  }, [storageKey, size])
  const change = (next: number | null) => setSizes(current => current[key] === next ? current : { ...current, [key]: next })
  return [(size === undefined ? saved : size) ?? initial, change] as const
}

export function usePanelResize({ storageKey, availableWidth, initialWidth = 280, minWidth = 220, maxWidth = 440, contentMinWidth = 480, side = 'left' }: {
  storageKey?: string
  availableWidth: number
  initialWidth?: number
  minWidth?: number
  maxWidth?: number
  contentMinWidth?: number
  side?: 'left' | 'right'
}) {
  const [preferred, setPreferred] = usePanelSize(storageKey, initialWidth, minWidth, maxWidth)
  const maximum = Math.max(minWidth, Math.min(maxWidth, availableWidth - contentMinWidth - PANEL_HANDLE_WIDTH))
  const columnWidth = useLayoutColumn()
  const lastColumn = columnWidth ? Math.floor(maximum / columnWidth) * columnWidth : maximum
  const firstColumn = columnWidth ? Math.min(lastColumn, Math.ceil(minWidth / columnWidth) * columnWidth) : minWidth
  const desired = columnWidth ? Math.round(preferred / columnWidth) * columnWidth : preferred
  const width = Math.max(firstColumn, Math.min(desired, lastColumn))
  return usePanelHandle(width, firstColumn, lastColumn, columnWidth, side, setPreferred)
}

// The side panels share a fixed budget in whole columns. Under pressure, keep
// the smaller request intact and divide the remaining columns evenly. Neither
// side depends on a measurement from a previous render.
export function usePairedPanelResize({ availableWidth, leftKey, rightKey, leftOpen, rightOpen, initialWidth, minWidth, maxWidth }: {
  availableWidth: number
  leftKey?: string
  rightKey?: string
  leftOpen: boolean
  rightOpen: boolean
  initialWidth: number
  minWidth: number
  maxWidth: number
}) {
  const column = useLayoutColumn()
  const step = column || 1
  const [left, setLeft] = usePanelSize(leftKey, initialWidth, minWidth, maxWidth)
  const [right, setRight] = usePanelSize(rightKey, initialWidth, minWidth, maxWidth)
  const min = Math.ceil(minWidth / step)
  const max = Math.floor(maxWidth / step)
  const columns = (size: number) => Math.max(min, Math.min(max, Math.round(size / step)))
  const total = Math.max(leftOpen && rightOpen ? 2 * min : min, Math.floor(availableWidth / step))
  let leftColumns = columns(left)
  let rightColumns = columns(right)
  if (leftOpen && rightOpen && leftColumns + rightColumns > total) {
    leftColumns = Math.max(total - rightColumns, Math.min(leftColumns, Math.ceil(total / 2)))
    rightColumns = total - leftColumns
  }
  const leftMax = Math.min(max, total - (leftOpen && rightOpen ? rightColumns : 0))
  const rightMax = Math.min(max, total - (leftOpen && rightOpen ? leftColumns : 0))
  return {
    left: usePanelHandle(Math.min(leftColumns, leftMax) * step, min * step, leftMax * step, column, 'left', setLeft),
    right: usePanelHandle(Math.min(rightColumns, rightMax) * step, min * step, rightMax * step, column, 'right', setRight),
  }
}

function usePanelHandle(width: number, firstColumn: number, lastColumn: number, columnWidth: number,
  side: 'left' | 'right', setPreferred: (next: number | null) => void) {
  const [resizing, setResizing] = useState(false)
  const stopRef = useRef<(() => void) | null>(null)
  useEffect(() => () => stopRef.current?.(), [])
  const clamp = (next: number) => {
    const snapped = columnWidth ? Math.round(next / columnWidth) * columnWidth : next
    return Math.max(firstColumn, Math.min(lastColumn, snapped))
  }
  const onPointerDown = (event: PointerEvent<HTMLDivElement>) => {
    if (event.button !== 0) return
    event.preventDefault()
    stopRef.current?.()
    const start = event.clientX
    const pointerId = event.pointerId
    let lastWidth = width
    setResizing(true)
    const move = (next: globalThis.PointerEvent) => {
      if (next.pointerId !== pointerId) return
      const nextWidth = clamp(width + (next.clientX - start) * (side === 'right' ? -1 : 1))
      if (nextWidth === lastWidth) return
      lastWidth = nextWidth
      setPreferred(nextWidth)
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
    const next = event.key === 'Home' ? firstColumn : event.key === 'End' ? lastColumn : clamp(width + step * (side === 'right' ? -1 : 1))
    if (next !== width) setPreferred(next)
  }
  return { width, minWidth: firstColumn, maxWidth: lastColumn, resizing, onPointerDown, onKeyDown, onDoubleClick: () => setPreferred(null) }
}

export function PanelResize({ resize, label, controls, className = 'panel-resize' }: {
  resize: ReturnType<typeof usePanelResize>
  label: string
  controls?: string
  className?: string
}) {
  return <div className={className} aria-controls={controls} role="separator" tabIndex={0} aria-label={label} title={label}
    aria-orientation="vertical" aria-valuemin={Math.round(resize.minWidth)} aria-valuemax={Math.round(resize.maxWidth)} aria-valuenow={Math.round(resize.width)}
    data-resizing={resize.resizing || undefined} onPointerDown={resize.onPointerDown} onKeyDown={resize.onKeyDown} onDoubleClick={resize.onDoubleClick} />
}
