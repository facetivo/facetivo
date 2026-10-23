import { useState } from 'react'
import { ArrowUpRightIcon, CheckIcon, ChevronRightIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import type { ChatMessage } from '@console/types'
import ToolGlyph from './ToolGlyph'

/**
 * One call, as a row that opens into what was asked and what came back.
 *
 * Collapsed it is one line: a chevron, the tool's own glyph, its name, and the arguments its
 * author said were worth a glance. That line is what a reader scrolling a conversation needs —
 * that something was looked up, and about what. The payload is one click away rather than always
 * on screen, because a result is a paragraph of JSON and the answer it fed is directly below it.
 */
export default function ToolCall({
  message,
  pendingCallId,
  onOpenPage,
}: {
  message: ChatMessage
  /** The parked call, if this is the one waiting on a person: its row is not finished. */
  pendingCallId?: string | null
  /** A call that wrote a page can hand it to the column beside this conversation. */
  onOpenPage?: (slug: string) => void
}) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const call = message.call
  const summary = call?.summary?.join(' · ') ?? ''
  const done = message.toolCallId !== pendingCallId
  // A page tool names the page it touched in its result; that is the handle to open it, and the
  // reason the panel does not need a file browser of its own.
  const page = onOpenPage ? pageOf(call?.name, message.content) : null

  return (
    <div className="wb-call" data-open={open || undefined}>
      <button
        type="button"
        className="wb-call-head"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        <ChevronRightIcon size={13} className="wb-call-chevron" />
        <ToolGlyph name={call?.icon} />
        <span className="wb-call-name">{call?.name ?? t('workbench.tool')}</span>
        {summary ? <span className="wb-call-chip">{summary}</span> : null}
        <span className="wb-call-state">{done ? <CheckIcon size={12} /> : null}</span>
      </button>

      {open ? (
        <div className="wb-call-panel">
          <p className="wb-call-label">{t('workbench.request')}</p>
          <pre className="wb-call-pre">{pretty(call?.arguments ?? '{}')}</pre>
          <div className="wb-call-rule" />
          <p className="wb-call-label">{t('workbench.result')}</p>
          <pre className="wb-call-pre">{pretty(message.content)}</pre>
          {page ? (
            <div className="wb-call-actions">
              <button
                type="button"
                className="wb-call-open"
                onClick={() => onOpenPage?.(page)}
              >
                <ArrowUpRightIcon size={13} />
                {t('workbench.openInArtifacts')}
              </button>
            </div>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}

/**
 * The page a document call touched, if any. Read from the result rather than from the arguments:
 * a write that created a page was called without a slug, and the slug in the answer is the only
 * place that knows what it became.
 */
function pageOf(name: string | undefined, content: string): string | null {
  if (!name?.startsWith('document_')) return null
  try {
    const payload = JSON.parse(content) as { slug?: unknown }
    return typeof payload.slug === 'string' && payload.slug ? payload.slug : null
  } catch {
    return null
  }
}

/**
 * A payload as it is worth reading: one line of JSON is unreadable at any width, and a value that
 * is already text is left exactly as the tool wrote it — re-indenting prose would be an edit.
 */
const pretty = (text: string) => {
  const trimmed = text.trim()
  if (!trimmed.startsWith('{') && !trimmed.startsWith('[')) return text
  try {
    return JSON.stringify(JSON.parse(trimmed), null, 2)
  } catch {
    return text
  }
}
