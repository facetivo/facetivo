import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { ActionBarMorePrimitive, ActionBarPrimitive, useAuiState } from '@assistant-ui/react'
import {
  CheckIcon,
  CopyIcon,
  DatabaseIcon,
  MoreIcon,
  ShareIcon,
  ThumbDownIcon,
  ThumbUpIcon,
} from '@console/components/icons'
import { useI18n } from '@console/i18n'
import type { ChatMessage } from '@console/types'

// A token count is a fact you sometimes want in full and mostly want out of the way, so the
// pill carries a rounded total and the breakdown lives one hover away. The rounding is
// coarser the larger the number is, because "1.3K" is a different claim from "1K" while
// "569K" and "569.3K" are not.
function compact(count: number): string {
  if (count >= 1_000_000) {
    const millions = count / 1_000_000
    return `${millions >= 10 ? Math.round(millions) : millions.toFixed(1)}M`
  }
  if (count >= 100_000) return `${Math.round(count / 1000)}K`
  if (count >= 1000) return `${(count / 1000).toFixed(1)}K`
  return String(count)
}

function thousands(count: number): string {
  return count.toLocaleString()
}

// The breakdown: what the turn was asked with, how much of that was already known, and what
// came out. `Cached` is a part of `Prompt`, so the uncached row is the subtraction — showing
// the three numbers without that relationship is how a usage panel ends up lying.
function UsageBreakdown({ message, id }: { message: ChatMessage; id: string }) {
  const { t } = useI18n()
  const { promptTokens, completionTokens, cachedTokens, cacheWriteTokens } = message.usage
  const total = promptTokens + completionTokens
  const hit = promptTokens > 0 ? (cachedTokens / promptTokens) * 100 : 0

  const rows: { label: string; value: string }[] = [
    { label: t('workbench.usageCacheHit'), value: `${hit.toFixed(1)}%` },
    { label: t('workbench.usageUncached'), value: `${thousands(promptTokens - cachedTokens)} tok` },
    { label: t('workbench.usageCacheRead'), value: `${thousands(cachedTokens)} tok` },
  ]
  // Only vendors that report a cache write have one; a row of zeros is a number pretending
  // to be information.
  if (cacheWriteTokens > 0) {
    rows.push({ label: t('workbench.usageCacheWrite'), value: `${thousands(cacheWriteTokens)} tok` })
  }
  rows.push({ label: t('workbench.usageOutput'), value: `${thousands(completionTokens)} tok` })

  return (
    <div className="wb-usage-pop" id={id} role="dialog" aria-label={t('workbench.usageTitle')}>
      <div className="wb-usage-pop-head">
        <span className="wb-usage-pop-title">
          <DatabaseIcon size={15} />
          {t('workbench.usageTitle')}
        </span>
        <span className="wb-usage-pop-total">{thousands(total)} tok</span>
      </div>
      <dl className="wb-usage-pop-rows">
        <div className="wb-usage-pop-row">
          <dt>{t('workbench.usageProvider')}</dt>
          <dd>
            {message.provider ? `${message.provider}/` : ''}
            {message.modelId}
          </dd>
        </div>
        {rows.map((row) => (
          <div className="wb-usage-pop-row" key={row.label}>
            <dt>{row.label}</dt>
            <dd>{row.value}</dd>
          </div>
        ))}
      </dl>
    </div>
  )
}

// How long the pointer has to rest on the pill before the breakdown appears, and how long it
// has to be away before it goes. The first is what keeps the row from flickering as the
// pointer crosses it on the way somewhere else; the second is what lets it be crossed — a
// gap with no grace period is a gap you cannot walk through.
const OPEN_DELAY = 180
const CLOSE_DELAY = 150

// The usage pill, its popover, and the fact that the popover must escape the transcript's
// scroll box: it is portalled and positioned from the trigger, the way the model picker is.
function UsagePill({ message }: { message: ChatMessage }) {
  const { t } = useI18n()
  const panelId = useId()
  // Where the panel goes, before it has been measured: `top` is above the pill with the
  // panel's own height subtracted, `bottom` is where it goes if there is no room above.
  const [anchor, setAnchor] = useState<
    { left: number; top: number; bottom: number; below: boolean } | null
  >(null)
  const triggerRef = useRef<HTMLButtonElement>(null)
  const panelRef = useRef<HTMLDivElement>(null)
  const openTimer = useRef<number | null>(null)
  const closeTimer = useRef<number | null>(null)
  const pinned = useRef(false)

  const cancel = (timer: { current: number | null }) => {
    if (timer.current !== null) {
      window.clearTimeout(timer.current)
      timer.current = null
    }
  }

  const open = () => {
    const rect = triggerRef.current?.getBoundingClientRect()
    if (rect) {
      setAnchor({ left: rect.left, top: rect.top - 10, bottom: rect.bottom + 10, below: false })
    }
  }

  const close = useCallback(() => {
    cancel(openTimer)
    cancel(closeTimer)
    pinned.current = false
    setAnchor(null)
  }, [])

  const toggle = () => {
    cancel(openTimer)
    cancel(closeTimer)
    if (anchor && pinned.current) {
      close()
    } else {
      pinned.current = true
      open()
    }
  }

  const scheduleOpen = () => {
    cancel(closeTimer)
    if (anchor || openTimer.current !== null) return
    openTimer.current = window.setTimeout(() => {
      openTimer.current = null
      open()
    }, OPEN_DELAY)
  }

  const scheduleClose = () => {
    cancel(openTimer)
    if (pinned.current || closeTimer.current !== null) return
    closeTimer.current = window.setTimeout(() => {
      closeTimer.current = null
      setAnchor(null)
    }, CLOSE_DELAY)
  }

  // The panel is wider and taller than the gap it opens into: on a phone the pill sits near
  // the right edge, and a panel laid out from there leaves the window. Measured before paint
  // and moved back inside — above the pill when there is room, below it when there is not.
  useLayoutEffect(() => {
    const node = panelRef.current
    if (!anchor || !node) return
    const margin = 8
    const box = node.getBoundingClientRect()
    let { left, top, below } = anchor
    let changed = false

    const overflowRight = box.right - (window.innerWidth - margin)
    if (overflowRight > 0) {
      left = Math.max(margin, left - overflowRight)
      changed = true
    }
    if (!below && box.top < margin) {
      below = true
      top = anchor.bottom
      changed = true
    }
    if (changed) setAnchor({ ...anchor, left, top, below })
  }, [anchor])

  useEffect(() => {
    if (!anchor) return
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') close()
    }
    const onPointerDown = (event: PointerEvent) => {
      if (!(event.target instanceof Node)) return
      if (triggerRef.current?.contains(event.target) || panelRef.current?.contains(event.target)) return
      close()
    }
    window.addEventListener('keydown', onKeyDown)
    document.addEventListener('pointerdown', onPointerDown)
    return () => {
      window.removeEventListener('keydown', onKeyDown)
      document.removeEventListener('pointerdown', onPointerDown)
    }
  }, [anchor, close])

  // A reply that scrolls out of view while its panel is open leaves the panel behind.
  useEffect(
    () => () => {
      cancel(openTimer)
      cancel(closeTimer)
    },
    [],
  )

  const total = message.usage.promptTokens + message.usage.completionTokens

  return (
    <>
      <button
        type="button"
        ref={triggerRef}
        className="wb-usage"
        aria-label={t('workbench.usageTitle')}
        aria-expanded={anchor !== null}
        aria-haspopup="dialog"
        aria-controls={panelId}
        onClick={toggle}
        onMouseEnter={scheduleOpen}
        onMouseLeave={scheduleClose}
        onBlur={scheduleClose}
      >
        <DatabaseIcon size={13} />
        {t('workbench.usage', { total: compact(total) })}
      </button>
      {anchor
        ? createPortal(
            <div
              ref={panelRef}
              className="wb-usage-anchor"
              role="presentation"
              data-below={anchor.below || undefined}
              style={{ left: anchor.left, top: anchor.top }}
              onMouseEnter={() => cancel(closeTimer)}
              onMouseLeave={scheduleClose}
            >
              <UsageBreakdown message={message} id={panelId} />
            </div>,
            document.body,
          )
        : null}
    </>
  )
}

// Under every reply, once it has stopped moving: what to do about it, what it cost, and when
// it happened. Copy takes the markdown source rather than the rendered text — taking a table
// out of a page and into an editor is the reason anybody copies.
//
// The model is in the breakdown rather than above the bubble because it is not part of
// reading the reply; it is part of accounting for it, which is what this row is for.
export default function MessageActions({
  message,
  onRate,
  onQuote,
  onShare,
  latest,
}: {
  message: ChatMessage
  onRate: (rating: number) => void
  onQuote?: () => void
  /** Sharing starts here, on the message, rather than from a bar of its own. */
  onShare?: (anchor: HTMLElement) => void
  /** The newest reply keeps its row on screen; the ones above it are hover-only. */
  latest?: boolean
}) {
  const { t, locale } = useI18n()
  const copied = useAuiState((state) => state.message.isCopied)
  const quoteAfterClose = useRef(false)

  // Clicking the rating already given takes it back: one control, two states, no separate
  // "clear" to find.
  const rate = (rating: number) => onRate(message.feedback === rating ? 0 : rating)

  // The time is the one fact here that nobody reads twice, so it waits for the row to be
  // pointed at rather than competing with the reply for attention.
  const at = new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit' }).format(
    new Date(message.createdAt),
  )

  return (
    <ActionBarPrimitive.Root
      autohide="never"
      className="wb-msg-actions"
      data-latest={latest || undefined}
    >
      <div className="wb-msg-tools">
        <ActionBarPrimitive.Copy
          copiedDuration={1400}
          className="wb-msg-action"
          title={copied ? t('workbench.copied') : t('workbench.copyMessage')}
          aria-label={copied ? t('workbench.copied') : t('workbench.copyMessage')}
        >
          {copied ? <CheckIcon size={14} /> : <CopyIcon size={14} />}
        </ActionBarPrimitive.Copy>
        <button
          type="button"
          className="wb-msg-action"
          data-active={message.feedback === 1 ? 'up' : undefined}
          aria-pressed={message.feedback === 1}
          title={t('workbench.rateUp')}
          aria-label={t('workbench.rateUp')}
          onClick={() => rate(1)}
        >
          <ThumbUpIcon size={14} />
        </button>
        <button
          type="button"
          className="wb-msg-action"
          data-active={message.feedback === -1 ? 'down' : undefined}
          aria-pressed={message.feedback === -1}
          title={t('workbench.rateDown')}
          aria-label={t('workbench.rateDown')}
          onClick={() => rate(-1)}
        >
          <ThumbDownIcon size={14} />
        </button>
        {onShare ? <button
          type="button"
          className="wb-msg-action"
          title={t('shared.action')}
          aria-label={t('shared.action')}
          onClick={(event) => onShare(event.currentTarget)}
        >
          <ShareIcon size={14} />
        </button> : null}
        <ActionBarMorePrimitive.Root>
          <ActionBarMorePrimitive.Trigger asChild>
            <button
              type="button"
              className="wb-msg-action"
              title={t('workbench.moreActions')}
              aria-label={t('workbench.moreActions')}
            >
              <MoreIcon size={14} />
            </button>
          </ActionBarMorePrimitive.Trigger>
          <ActionBarMorePrimitive.Content
            className="wb-action-menu"
            side="top"
            align="start"
            aria-label={t('workbench.moreActions')}
            onCloseAutoFocus={(event) => {
              if (!quoteAfterClose.current) return
              event.preventDefault()
              quoteAfterClose.current = false
              onQuote?.()
            }}
          >
            <ActionBarMorePrimitive.Item asChild>
              <ActionBarPrimitive.ExportMarkdown
                className="wb-action-menu-item"
                filename={`${message.id}.md`}
              >
                {t('workbench.exportMarkdown')}
              </ActionBarPrimitive.ExportMarkdown>
            </ActionBarMorePrimitive.Item>
            {onQuote ? (
              <ActionBarMorePrimitive.Item asChild>
                <button type="button" className="wb-action-menu-item" onClick={() => { quoteAfterClose.current = true }}>
                  {t('workbench.quoteReply')}
                </button>
              </ActionBarMorePrimitive.Item>
            ) : null}
          </ActionBarMorePrimitive.Content>
        </ActionBarMorePrimitive.Root>
      </div>

      {message.usage.promptTokens > 0 || message.usage.completionTokens > 0 ? (
        <UsagePill message={message} />
      ) : null}

      {message.status === 'partial' ? (
        <span className="wb-msg-fact">{t('workbench.stopped')}</span>
      ) : null}

      <time className="wb-msg-time" dateTime={message.createdAt}>
        {at}
      </time>
    </ActionBarPrimitive.Root>
  )
}
