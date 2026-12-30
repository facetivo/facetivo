import { useLayoutEffect, useMemo, useRef, useState } from 'react'
import { useLocation, useNavigationType } from 'react-router-dom'

type Position = { messageId: string; offset: number }

// Keep only an anchor and its distance from the top for recent browser history entries.
const positions = new Map<string, Position>()
const atBottom = (viewport: HTMLElement) => viewport.scrollHeight - viewport.clientHeight - viewport.scrollTop <= 1

function remember(key: string, viewport: HTMLElement) {
  if (!viewport.clientHeight) return
  positions.delete(key)
  if (atBottom(viewport)) return
  const { top, bottom } = viewport.getBoundingClientRect()
  for (const message of viewport.querySelectorAll<HTMLElement>('[data-message-id]')) {
    const rect = message.getBoundingClientRect()
    if (rect.top >= bottom) break
    if (rect.bottom <= top || !message.dataset.messageId) continue
    positions.set(key, { messageId: message.dataset.messageId, offset: rect.top - top })
    if (positions.size > 50) positions.delete(positions.keys().next().value!)
    break
  }
}

export function useThreadPosition(scope: string, activeId: string | null, ready: boolean) {
  const { key: entry } = useLocation()
  const navigation = useNavigationType()
  const key = activeId ? JSON.stringify([scope, activeId, entry]) : null
  const position = useMemo(() => key && navigation === 'POP' ? positions.get(key) : undefined, [key, navigation])
  const viewportRef = useRef<HTMLDivElement>(null)
  const [autoScroll, setAutoScroll] = useState(!position)
  // Re-enable follow on the click itself. More text may arrive before the next scroll event.
  const resumeFollow = () => setAutoScroll(true)

  useLayoutEffect(() => {
    const viewport = viewportRef.current
    if (!viewport || !key || !ready) return
    if (position) {
      const anchor = Array.from(viewport.querySelectorAll<HTMLElement>('[data-message-id]'))
        .find((message) => message.dataset.messageId === position.messageId)
      viewport.scrollTop = anchor
        ? viewport.scrollTop + anchor.getBoundingClientRect().top - viewport.getBoundingClientRect().top - position.offset
        : viewport.scrollHeight
      setAutoScroll(atBottom(viewport))
    }
    // A compact artifact temporarily hides the viewport. Keep the current reading
    // mode while its dimensions are zero so showing the chat won't pull it down.
    const follow = () => {
      if (viewport.clientHeight) setAutoScroll(atBottom(viewport))
    }
    viewport.addEventListener('scroll', follow)
    return () => {
      viewport.removeEventListener('scroll', follow)
      remember(key, viewport)
    }
  }, [key, position, ready])

  return { viewportRef, restorePosition: Boolean(position), autoScroll, resumeFollow }
}
