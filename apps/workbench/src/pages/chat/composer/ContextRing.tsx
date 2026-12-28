import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react'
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

interface ContextRingProps {
  context: ChatContext | undefined
}

export default function ContextRing({ context }: ContextRingProps) {
  const { t, locale } = useI18n()
  const tooltipId = useId()
  const [anchor, setAnchor] = useState<{ right: number; bottom: number } | null>(null)
  const triggerRef = useRef<HTMLButtonElement>(null)
  const panelRef = useRef<HTMLDivElement>(null)
  const openTimer = useRef<number | null>(null)
  const closeTimer = useRef<number | null>(null)

  useEffect(() => () => {
    if (openTimer.current !== null) window.clearTimeout(openTimer.current)
    if (closeTimer.current !== null) window.clearTimeout(closeTimer.current)
  }, [])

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
    const right = Math.max(margin, Math.min(anchor.right, window.innerWidth - box.width - margin))
    const bottom = Math.max(margin, Math.min(anchor.bottom, window.innerHeight - box.height - margin))
    if (right !== anchor.right || bottom !== anchor.bottom) setAnchor({ right, bottom })
  }, [anchor, context])

  if (!context || (!context.estimated && !context.measured) || context.window <= 0) return null

  const percent = (context.used / context.window) * 100
  const current = contextTone(percent)
  const parts = [
    { key: 'system', label: t('workbench.contextSystem'), value: context.system },
    { key: 'tools', label: t('workbench.contextTools'), value: context.tools },
    { key: 'conversation', label: t('workbench.contextConversation'), value: context.conversation },
    { key: 'calls', label: t('workbench.contextToolCalls'), value: context.toolCalls ?? 0 },
    { key: 'results', label: t('workbench.contextToolResults'), value: context.toolResults ?? 0 },
    { key: 'reasoning', label: t('workbench.contextReasoning'), value: context.reasoning ?? 0 },
    { key: 'images', label: t('workbench.contextAttachments'), value: context.attachments ?? 0 },
  ].filter((part) => part.value > 0)
  // Preserve proportions even when the estimate exceeds the configured window.
  const share = (tokens: number) => tokens / Math.max(context.used, context.window)
  let start = 0
  const arcs = parts.map((part) => {
    const length = share(part.value) * CIRCUMFERENCE
    const arc = { ...part, length, offset: -start }
    start += length
    return arc
  })

  return (
    <>
      <button
        ref={triggerRef}
        type="button"
        className="wb-ring"
        aria-label={t(context.estimated ? 'workbench.contextEstimateLabel' : 'workbench.contextUsage', {
          percent: percent.toFixed(1),
        })}
        aria-describedby={anchor ? tooltipId : undefined}
        onKeyDown={(event) => {
          if (event.key === 'Escape') {
            cancel(openTimer)
            setAnchor(null)
          }
        }}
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
          {arcs.map((arc) => (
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
              id={tooltipId}
              role="tooltip"
              onMouseEnter={() => cancel(closeTimer)}
              onMouseLeave={scheduleClose}
            >
              <div className="wb-ring-pop-head">
                <span data-tone={current}>
                  {t(context.estimated ? 'workbench.contextEstimated' : 'workbench.contextUsed', {
                    percent: percent.toFixed(1),
                  })}
                </span>
                <span className="wb-ring-pop-count">
                  {context.used.toLocaleString(locale)} / {context.window.toLocaleString(locale)}
                </span>
              </div>
              {/* Stacked, one colour per part: the ring says how full, this says with what. */}
              <div className="wb-ring-pop-bar">
                {parts.map((part) => (
                  <span
                    key={part.key}
                    data-kind={part.key}
                    style={{ width: `${share(part.value) * 100}%` }}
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
                    <dd>
                      {part.value.toLocaleString(locale)}{' '}
                      <span>{((part.value / context.window) * 100).toFixed(1)}%</span>
                    </dd>
                  </div>
                ))}
              </dl>
              {context.lastPrompt ? (
                <div className="wb-ring-pop-last">
                  <span>{t('workbench.contextLast')}</span>
                  <span>{context.lastPrompt.toLocaleString(locale)} tokens</span>
                </div>
              ) : null}
            </div>,
            document.body,
          )
        : null}
    </>
  )
}
