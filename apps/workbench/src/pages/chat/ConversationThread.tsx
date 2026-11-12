import { createContext, useContext, useEffect, useMemo, useState } from 'react'
import {
  ActionBarPrimitive, ThreadPrimitive, MessagePrimitive, MessagePartPrimitive,
  type TextMessagePartProps, type ReasoningMessagePartProps, type ToolCallMessagePartProps,
} from '@assistant-ui/react'
import type { ChatMessage, ConversationTool } from '@console/types'
import { CopyIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import InlineMessage from '../../components/InlineMessage'
import { inlineTags, PICTURE_TAG } from '@console/lib/inlineTags'
import Markdown from '../../components/Markdown'
import Reasoning from '../../components/Reasoning'
import ToolCall from '../../components/ToolCall'
import MessageActions from '../../components/MessageActions'
import CompactionSeam from '../../components/CompactionSeam'
import { documentArtifactId, type ProjectedMessage, toolMessage } from './conversationProjection'

interface RenderContext {
  entry: ProjectedMessage
  tools: ConversationTool[]
  pendingCallId?: string
  paused: boolean
  onShowQuestion?: () => void
  onOpenPage: (reference: string) => void
}
const PartContext = createContext<RenderContext | null>(null)

function TextPart({ text, status }: TextMessagePartProps) {
  const context = useContext(PartContext)!
  // assistant-ui only quotes a message that marks a selectable region; the answer body is it.
  return <div className="wb-bubble" data-sending={context.entry.optimistic || undefined}
    data-aui-quote-selectable={context.entry.role === 'user' ? undefined : 'true'}>
    {context.entry.role === 'user' ? text : <>
      <Markdown text={text} streaming={status.type === 'running' && !context.paused} />
      {!context.paused ? <MessagePartPrimitive.InProgress><span className="wb-stream-marker" aria-hidden="true"><span /><span /><span /></span></MessagePartPrimitive.InProgress> : null}
    </>}
  </div>
}

function ReasoningPart({ text, status }: ReasoningMessagePartProps) {
  const { paused } = useContext(PartContext)!
  const active = status.type === 'running'
  const [elapsed, setElapsed] = useState(0)
  useEffect(() => {
    if (!active || paused) return
    const timer = setInterval(() => setElapsed((value) => value + 1), 1000)
    return () => clearInterval(timer)
  }, [active, paused])
  return <Reasoning text={text} active={active} elapsed={elapsed} stalled={paused} />
}

function BackendTool({ toolCallId, toolName, argsText, result, isError }: ToolCallMessagePartProps) {
  const { t } = useI18n()
  const context = useContext(PartContext)!
  const source = context.entry.source
  const tool = context.entry.tool ?? context.tools.find((one) => one.id === toolCallId) ?? {
    id: toolCallId, conversationId: source?.conversationId ?? '', turnId: source?.turnId,
    name: toolName, arguments: argsText, result: typeof result === 'string' ? result : undefined,
    status: isError ? 'failed' : result === undefined ? 'pending' : 'ok',
    version: source?.version ?? 0, createdAt: source?.createdAt ?? '',
  } satisfies ConversationTool
  const reference = documentArtifactId(tool.result)
  const props = {
    message: toolMessage(tool, source), tool,
    pendingCallId: context.pendingCallId, paused: context.paused,
    onShowQuestion: tool.id === context.pendingCallId ? context.onShowQuestion : undefined,
    onOpenPage: reference ? undefined : context.onOpenPage,
  }
  return <div className="aui-tool"><ToolCall {...props} />
    {reference ? <button type="button" className="wb-call-open" onClick={() => context.onOpenPage(reference)}>{t('workbench.openInArtifacts')}</button> : null}
  </div>
}

export function ConversationThread({ messages, tools, pendingCallId, paused = false, onShowQuestion, onOpenPage, onRate, onReuse, onQuote }: {
  messages: ProjectedMessage[]
  tools: ConversationTool[]
  pendingCallId?: string
  paused?: boolean
  onShowQuestion?: () => void
  onOpenPage: (reference: string) => void
  onRate: (messageId: string, rating: number) => void
  onReuse?: () => void
  onQuote?: (message: ChatMessage) => void
}) {
  const { t } = useI18n()
  const byId = useMemo(() => new Map(messages.map((entry, index) => {
    const previous = messages[index - 1]
    const kind = entry.summary !== undefined ? 'summary' : entry.tool ? 'tool'
      : entry.source?.role === 'reasoning' ? 'reasoning' : entry.role === 'user' ? 'user' : 'answer'
    const turnId = entry.source?.turnId ?? entry.tool?.turnId
    const previousTurnId = previous?.source?.turnId ?? previous?.tool?.turnId
    const auxiliary = Boolean(entry.tool || entry.source?.role === 'reasoning' ||
      previous?.tool || previous?.source?.role === 'reasoning')
    const compact = auxiliary && Boolean(turnId) && turnId === previousTurnId &&
      entry.role === 'assistant' && previous?.role === 'assistant' &&
      entry.summary === undefined && previous.summary === undefined
    return [entry.id, { entry, kind, compact }]
  })), [messages])
  const components = useMemo(() => {
    const names = new Set(tools.map((tool) => tool.name))
    for (const message of messages) {
      if (typeof message.content === 'string') continue
      for (const part of message.content) if (part.type === 'tool-call') names.add(part.toolName)
    }
    return { Text: TextPart, Reasoning: ReasoningPart, tools: {
      by_name: Object.fromEntries([...names].map((name) => [name, BackendTool])), Fallback: BackendTool,
    } }
  }, [messages, tools])
  const latest = [...messages].reverse().find((entry) => entry.actionable)?.id
  return <ThreadPrimitive.Messages>{({ message }) => {
    const projected = byId.get(message.id)
    if (!projected) return null
    const { entry, kind, compact } = projected
    return <PartContext.Provider value={{ entry, tools, pendingCallId, paused, onShowQuestion, onOpenPage }}>
      <MessagePrimitive.Root asChild>
        <article data-role={entry.role} data-kind={kind} data-state={entry.status?.type} data-compact={compact || undefined} className={`wb-msg wb-aui-message aui-message ${entry.summary !== undefined ? 'wb-msg-summary'
          : entry.role === 'user' ? 'wb-msg-user' : 'wb-msg-agent'}`}>
          {entry.summary !== undefined ? <CompactionSeam content={entry.summary} /> : <>
            <div className="wb-turn">
              {/* A message that points at a picture is drawn by hand: the badge sits where its
                  reference sits, which is the whole reason the reference is in the text at all. */}
              {entry.role === 'user' && inlineTags(entry.source?.content ?? '').some((one) => one.tag === PICTURE_TAG)
                ? <InlineMessage content={entry.source!.content} />
                : <MessagePrimitive.Parts components={components} unstable_showEmptyOnNonTextEnd={false} />}
            </div>
            {entry.actionable && entry.source ? <MessageActions
              message={entry.source} latest={entry.id === latest}
              onRate={(rating) => onRate(entry.source!.id, rating)}
              onQuote={onQuote ? () => onQuote(entry.source!) : undefined}
            /> : null}
            {entry.role === 'user' && entry.source && !entry.optimistic ? <ActionBarPrimitive.Root className="wb-msg-actions wb-user-actions" autohide="never">
              <ActionBarPrimitive.Copy className="wb-msg-action" copiedDuration={1400} aria-label={t('workbench.copyInput')} title={t('workbench.copyInput')}><CopyIcon size={14} /></ActionBarPrimitive.Copy>
              <ThreadPrimitive.Suggestion prompt={entry.source.content} send={false} clearComposer className="wb-reuse-input" onClick={onReuse}>{t('workbench.reuseInput')}</ThreadPrimitive.Suggestion>
            </ActionBarPrimitive.Root> : null}
          </>}
        </article>
      </MessagePrimitive.Root>
    </PartContext.Provider>
  }}</ThreadPrimitive.Messages>
}
