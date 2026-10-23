import { useState } from 'react'
import { ChevronRightIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import type { ChatMessage } from '@console/types'
import ToolCall from './ToolCall'

/**
 * The calls of one step, folded into a line that says how many there were.
 *
 * A step that reaches for three tools writes three rows into the conversation, and three rows is
 * a paragraph of machinery between one thing a person said and the answer to it. The line that
 * counts them is the whole of what reading needs; opening it gives back the rows, each of which
 * still opens into its own payload.
 *
 * Open to begin with, unlike a single call: a group exists to be counted, and a count nobody can
 * expand is a summary of nothing.
 */
export default function ToolTimeline({
  messages,
  pendingCallId,
  onOpenPage,
}: {
  messages: ChatMessage[]
  /** The parked call, if one of these is waiting on a person. */
  pendingCallId?: string | null
  onOpenPage?: (slug: string) => void
}) {
  const { t } = useI18n()
  const [open, setOpen] = useState(true)

  return (
    <div className="wb-steps" data-open={open || undefined}>
      <button
        type="button"
        className="wb-steps-head"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        <ChevronRightIcon size={13} className="wb-steps-chevron" />
        <span className="wb-steps-label">
          {t('workbench.toolSteps', { count: messages.length })}
        </span>
      </button>
      {open ? (
        <div className="wb-steps-body">
          {messages.map((message) => (
            <ToolCall
              key={message.id}
              message={message}
              pendingCallId={pendingCallId}
              onOpenPage={onOpenPage}
            />
          ))}
        </div>
      ) : null}
    </div>
  )
}
