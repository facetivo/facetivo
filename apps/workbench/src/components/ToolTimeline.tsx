import { useId, useState } from 'react'
import { ChevronRightIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import type { ChatMessage, ConversationTool } from '@console/types'
import ToolCall, { resolveToolState, ToolStateBadge } from './ToolCall'
import type { ToolState } from './ToolCall'

export interface ToolTimelineProps {
  messages: ChatMessage[]
  pendingCallId?: string | null
  toolsByCallId?: ReadonlyMap<string, ConversationTool>
  onOpenPage?: (slug: string) => void
  onOpenDocument?: (id: string) => void
}

export default function ToolTimeline({ messages, pendingCallId, toolsByCallId, onOpenPage, onOpenDocument }: ToolTimelineProps) {
  const { t } = useI18n()
  const [open, setOpen] = useState(true)
  const bodyId = useId()
  const toolOf = (message: ChatMessage) => toolsByCallId?.get(message.toolCallId ?? message.id)
  const counts = new Map<ToolState, number>()
  for (const message of messages) {
    const state = resolveToolState(message, toolOf(message), pendingCallId)
    counts.set(state, (counts.get(state) ?? 0) + 1)
  }
  const order: ToolState[] = ['failed', 'awaiting_input', 'pending', 'interrupted', 'cancelled', 'ok', 'unknown']
  const state = order.find((value) => counts.has(value)) ?? 'unknown'

  return (
    <div className="wb-steps" data-open={open || undefined} data-state={state}>
      <button type="button" className="wb-steps-head" aria-expanded={open} aria-controls={bodyId} onClick={() => setOpen(!open)}>
        <ChevronRightIcon size={13} className="wb-steps-chevron" />
        <span className="wb-steps-label">{t('workbench.toolSteps', { count: messages.length })}</span>
        <span className="wb-steps-states">
          {order.filter((value) => counts.has(value)).map((value) => (
            <span className="wb-steps-status" key={value}>
              <span>{counts.get(value)}</span>
              <ToolStateBadge state={value} />
            </span>
          ))}
        </span>
      </button>
      {open ? (
        <div id={bodyId} className="wb-steps-body">
          {messages.map((message) => (
            <ToolCall key={message.id} message={message} tool={toolOf(message)} pendingCallId={pendingCallId} onOpenPage={onOpenPage} onOpenDocument={onOpenDocument} />
          ))}
        </div>
      ) : null}
    </div>
  )
}
