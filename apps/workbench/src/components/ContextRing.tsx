import { useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { useI18n } from '@console/i18n'
import type { ChatContext } from '@console/types'

// A ring of the window, filling clockwise from the top. Small on purpose: it is a gauge you
// glance at, and the numbers behind it are one hover away.
const SIZE = 18
const STROKE = 2.5
const RADIUS = (SIZE - STROKE) / 2
const CIRCUMFERENCE = 2 * Math.PI * RADIUS

// The same two thresholds assistant-ui's context display draws at: quiet until two thirds
// full, amber when the end is in sight, red when the next turn is the one that will not fit.
// The name travels to the DOM so both shapes — ring and bar — read their colour from one place.
export type ContextTone = 'low' | 'warning' | 'critical'

export function contextTone(percent: number): ContextTone {
  if (percent > 85) return 'critical'
  if (percent >= 65) return 'warning'
  return 'low'
}

function compact(tokens: number): string {
  if (tokens >= 1_000_000) return `${(tokens / 1_000_000).toFixed(1)}M`
  if (tokens >= 1000) return `${(tokens / 1000).toFixed(1)}K`
  return String(tokens)
}

interface ContextRingProps {
  context: ChatContext | undefined
}

// The ring is what is left of the window, not what a reply cost: the same number the next
// request will be judged against. It draws nothing at all until a reply has reported usage,
// because a gauge filled from a guess teaches the reader to trust the wrong thing.
export default function ContextRing({ context }: ContextRingProps) {
  const { t } = useI18n()
  const [anchor, setAnchor] = useState<{ right: number; bottom: number } | null>(null)
  const triggerRef = useRef<HTMLButtonElement>(null)
  const panelRef = useRef<HTMLDivElement>(null)
  const openTimer = useRef<number | null>(null)
  const closeTimer = useRef<number | null>(null)

  const cancel = (timer: { current: number | null }) => {
    if (timer.current !== null) {
      window.clearTimeout(timer.current)
      timer.current = null
    }
  }

  const scheduleOpen = () => {
    cancel(closeTimer)
    if (anchor || openTimer.current !== null) return
    openTimer.current = window.setTimeout(() => {
      openTimer.current = null
      const rect = triggerRef.current?.getBoundingClientRect()
      if (!rect) return
      setAnchor({
        right: Math.max(8, window.innerWidth - rect.right),
        bottom: window.innerHeight - rect.top + 8,
      })
    }, 140)
  }

  const scheduleClose = () => {
    cancel(openTimer)
    if (closeTimer.current !== null) return
    closeTimer.current = window.setTimeout(() => {
      closeTimer.current = null
      setAnchor(null)
    }, 140)
  }

  // The panel is wider than the ring it hangs from, so it is pulled back inside the window
  // before it is painted — the same correction the usage pill needs.
  useLayoutEffect(() => {
    const node = panelRef.current
    if (!anchor || !node) return
    const margin = 8
    const box = node.getBoundingClientRect()
    const overflow = box.right - (window.innerWidth - margin)
    if (overflow > 0) setAnchor({ ...anchor, right: anchor.right + overflow })
  }, [anchor])

  if (!context?.measured || context.window <= 0) return null

  const percent = Math.min(100, (context.used / context.window) * 100)
  const current = contextTone(percent)

  // Three parts, three colours: what the window is made of is a different question from how
  // full it is, and the ring and the bar both answer the first one — the number answers the
  // second.
  const parts = [
    { key: 'system', label: t('workbench.contextSystem'), value: context.system },
    { key: 'tools', label: t('workbench.contextTools'), value: context.tools },
    { key: 'conversation', label: t('workbench.contextConversation'), value: context.conversation },
  ]
  const share = (tokens: number) => (context.window > 0 ? (tokens / context.window) * 100 : 0)

  // The ring is the same stacked reading as the bar, bent into a circle: one arc per part,
  // each as long as its share of the window. A small gap between arcs so two neighbours of
  // similar length read as two arcs rather than one.
  const gap = 1.2
  // A part worth a tenth of a percent is still a part: without a floor the three arcs of a
  // fresh thread are invisible, and an invisible arc reads as "nothing there". The floor costs
  // a little honesty about the first few percent, which is the same trade the bar makes.
  const minArc = 2.5
  let start = 0
  const arcs = parts.map((part) => {
    const span = (share(part.value) / 100) * CIRCUMFERENCE
    const length = part.value > 0 ? Math.max(minArc, span - gap) : 0
    const arc = { ...part, length, offset: -start }
    start += span
    return arc
  })

  return (
    <>
      <button
        ref={triggerRef}
        type="button"
        className="wb-ring"
        aria-label={t('workbench.contextUsage', { percent: percent.toFixed(1) })}
        aria-expanded={anchor !== null}
        onMouseEnter={scheduleOpen}
        onMouseLeave={scheduleClose}
        onFocus={scheduleOpen}
        onBlur={scheduleClose}
      >
        <svg width={SIZE} height={SIZE} viewBox={`0 0 ${SIZE} ${SIZE}`} aria-hidden="true">
          <circle
            className="wb-ring-track"
            cx={SIZE / 2}
            cy={SIZE / 2}
            r={RADIUS}
            fill="none"
            strokeWidth={STROKE}
          />
          {arcs
            .filter((arc) => arc.length > 0)
            .map((arc) => (
              <circle
                key={arc.key}
                className="wb-ring-fill"
                data-kind={arc.key}
                cx={SIZE / 2}
                cy={SIZE / 2}
                r={RADIUS}
                fill="none"
                strokeWidth={STROKE}
                strokeDasharray={`${arc.length} ${CIRCUMFERENCE - arc.length}`}
                strokeDashoffset={arc.offset}
                transform={`rotate(-90 ${SIZE / 2} ${SIZE / 2})`}
              />
            ))}
        </svg>
      </button>

      {anchor
        ? createPortal(
            <div
              ref={panelRef}
              className="wb-ring-pop"
              style={{ right: anchor.right, bottom: anchor.bottom }}
              role="tooltip"
              onMouseEnter={() => cancel(closeTimer)}
              onMouseLeave={scheduleClose}
            >
              <div className="wb-ring-pop-head">
                <span data-tone={current}>
                  {t('workbench.contextUsed', { percent: percent.toFixed(1) })}
                </span>
                <span className="wb-ring-pop-count">
                  {compact(context.used)} / {compact(context.window)}
                </span>
              </div>
              {/* Stacked, one colour per part: the ring says how full, this says with what. */}
              <div className="wb-ring-pop-bar">
                {parts
                  .filter((part) => part.value > 0)
                  .map((part) => (
                    <span
                      key={part.key}
                      data-kind={part.key}
                      style={{ width: `${share(part.value)}%` }}
                    />
                  ))}
              </div>
              <dl className="wb-ring-pop-rows">
                {parts.map((part) => (
                  <div className="wb-ring-pop-row" key={part.key}>
                    <dt>
                      <span className="wb-ring-pop-swatch" data-kind={part.key} aria-hidden="true" />
                      {part.label}
                    </dt>
                    <dd>{share(part.value).toFixed(1)}%</dd>
                  </div>
                ))}
              </dl>
            </div>,
            document.body,
          )
        : null}
    </>
  )
}
