import { useEffect, useRef } from 'react'
import { Spinner } from '@console/components/ui'

/**
 * The bottom of a list: reaching it asks for the next page.
 *
 * It draws itself only where there is more — the caller decides that — so the edge of a complete
 * list stays the edge of the list. The observer is rebuilt whenever a fetch finishes, which is what
 * carries a reader who is already at the bottom on to the page after that, instead of leaving them
 * on an edge that has stopped moving.
 */
export default function LoadMore({ fetching, onReach }: { fetching: boolean; onReach: () => void }) {
  const node = useRef<HTMLDivElement | null>(null)
  // The callback changes on every render; the observer is not rebuilt for that.
  const reach = useRef(onReach)
  reach.current = onReach

  useEffect(() => {
    const element = node.current
    if (!element || fetching) return
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting)) reach.current()
      },
      { rootMargin: '160px' },
    )
    observer.observe(element)
    return () => observer.disconnect()
  }, [fetching])

  return <div ref={node} className="wb-load-more">{fetching ? <Spinner /> : null}</div>
}
