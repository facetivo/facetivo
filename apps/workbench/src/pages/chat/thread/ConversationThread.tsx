import { createContext, useContext, useEffect, useMemo, useState } from 'react'
import {
  ActionBarPrimitive, ThreadPrimitive, MessagePrimitive, MessagePartPrimitive, useAuiState,
  type TextMessagePartProps, type ReasoningMessagePartProps, type ToolCallMessagePartProps,
} from '@assistant-ui/react'
import type { ChatMessage, ConversationTool } from '@console/types'
import { BookOpenIcon, CopyIcon, DashboardIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { Link } from 'react-router-dom'
import InlineMessage from './InlineMessage'
import { inlineTags, PICTURE_TAG } from '@console/lib/inlineTags'
import Markdown from '../../../components/content/Markdown'
import Reasoning from './Reasoning'
import ToolCall from './ToolCall'
import MessageActions from './MessageActions'
import CompactionSeam from './CompactionSeam'
import { dashboardArtifact, documentArtifactId, type ProjectedMessage, toolMessage } from '../state/conversationProjection'
import { messageDashboard, withoutMessageDashboard } from '../artifacts/artifactReference'

type OpenDashboard = (id: string, groupId?: string | null) => void

interface RenderContext {
  entry: ProjectedMessage
  tools: ConversationTool[]
  pendingCallId?: string
  paused: boolean
  /** Sharing starts on a message: the row's own icon, anchored where it was clicked. */
  onShare?: (messageId: string, anchor: HTMLElement) => void
  onShowQuestion?: () => void
  onOpenPage: (reference: string) => void
  onOpenDashboard?: OpenDashboard
}
const PartContext = createContext<RenderContext | null>(null)

function TextPart({ text, status }: TextMessagePartProps) {
  const context = useContext(PartContext)!
  // assistant-ui only quotes a message that marks a selectable region; the answer body is it.
  return <div className="wb-bubble"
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
  const reference = tool.name.startsWith('external_') ? null : documentArtifactId(tool.result)
  const dashboard = dashboardArtifact(tool)
  const props = {
    message: toolMessage(tool, source), tool,
    pendingCallId: context.pendingCallId, paused: context.paused,
    onShowQuestion: tool.id === context.pendingCallId ? context.onShowQuestion : undefined,
    onOpenPage: reference ? undefined : context.onOpenPage,
    onOpenDashboard: dashboard ? undefined : context.onOpenDashboard,
  }
  return <div className="aui-tool"><ToolCall {...props} />
    {reference ? <button type="button" className="wb-call-open" onClick={() => context.onOpenPage(reference)}>{t('workbench.openInArtifacts')}</button> : null}
    {dashboard && context.onOpenDashboard ? <button type="button" className="wb-call-open" onClick={() =>
      context.onOpenDashboard?.(dashboard.artifact.id, dashboard.groupId)}>{t('workbench.openInArtifacts')}</button> : null}
  </div>
}

// One container per half a share can pick: a question, or the answer that followed it. The box lives
// on this container rather than on a message, because a half is a run of messages — a reasoning
// trace, tool rows and text — and hanging the box on "the first message" is a guess that fails the
// moment the first message is one that cannot be published.
type Group = { key: string; unit: string | null; ids: string[] }

const GroupContext = createContext<{
  byId: Map<string, { entry: ProjectedMessage; kind: string; compact: boolean }>
  components: Parameters<typeof MessagePrimitive.Parts>[0]['components']
  tools: ConversationTool[]
  pendingCallId?: string
  paused: boolean
  latest?: string
  onShare?: (messageId: string, anchor: HTMLElement) => void
  onShowQuestion?: () => void
  onOpenPage: (reference: string) => void
  onOpenDashboard?: OpenDashboard
  onRate: (messageId: string, rating: number) => void
  onReuse?: (text: string) => void
  onQuote?: (message: ChatMessage) => void
} | null>(null)

// Rendered by `ThreadPrimitive.Unstable_MessageById` inside a group: the primitive says which message
// this is, the group says which half it belongs to, and nothing about the box is decided here.
function GroupMessage() {
  const id = useAuiState((state) => state.message.id)
  const context = useContext(GroupContext)
  const { t } = useI18n()
  if (!context) return null
  const projected = context.byId.get(id)
  if (!projected) return null
  const { entry, kind, compact } = projected
  const userText = entry.role === 'user' && entry.source ? withoutMessageDashboard(entry.source.content) : ''
  const dashboard = entry.role === 'user' && entry.source ? messageDashboard(entry.source.content) : null
  return <PartContext.Provider value={{ entry, tools: context.tools, pendingCallId: context.pendingCallId,
    paused: context.paused, onShowQuestion: context.onShowQuestion, onOpenPage: context.onOpenPage,
    onOpenDashboard: context.onOpenDashboard }}>
    <MessagePrimitive.Root asChild>
      <article data-role={entry.role} data-kind={kind} data-state={entry.status?.type} data-compact={compact || undefined}
        aria-busy={entry.optimistic || entry.status?.type === 'running' || undefined}
        className={`wb-msg wb-aui-message aui-message ${entry.summary !== undefined ? 'wb-msg-summary'
        : entry.role === 'user' ? 'wb-msg-user' : 'wb-msg-agent'}`}>
        {entry.summary !== undefined ? <CompactionSeam content={entry.summary} /> : <>
          <div className="wb-turn">
            {/* A message that points at a picture is drawn by hand: the badge sits where its
                reference sits, which is the whole reason the reference is in the text at all. */}
            {inlineTags(userText).some((one) => one.tag === PICTURE_TAG)
              // The bubble is not the parts' business: a message drawn by hand still sits in one, or a
              // question with a picture in it stops looking like a question.
              ? <div className="wb-bubble">
                  <InlineMessage content={userText} />
                </div>
              : <MessagePrimitive.Parts components={context.components} unstable_showEmptyOnNonTextEnd={false} />}
          </div>
          {entry.role === 'user' && (dashboard && context.onOpenDashboard || entry.source?.briefs?.length) ?
            <ul className="wb-handbook-references wb-message-briefs" aria-label={t(dashboard ? 'workbench.messageReferences' : 'handbook.messageBriefs')}>
            {dashboard && context.onOpenDashboard ? <li>
              <button type="button" className="wb-handbook-reference" onClick={() => context.onOpenDashboard?.(dashboard.id)}>
                <DashboardIcon size={13} aria-hidden="true" /><span>{t('artifacts.dashboard')}</span>
              </button>
            </li> : null}
            {entry.source?.briefs?.map((brief) => <li key={brief.id}>
              <Link className="wb-handbook-reference" to={brief.href} title={brief.title}>
                <BookOpenIcon size={13} /><span>{brief.title}</span>
              </Link>
            </li>)}
          </ul> : null}
          {entry.source?.status === 'partial' && !entry.actionable && kind === 'answer'
            ? <span className="wb-chat-message-state" role="status">{t('workbench.stopped')}</span> : null}
          {entry.actionable && entry.source ? <MessageActions
            message={entry.source} latest={entry.id === context.latest}
            onRate={(rating) => context.onRate(entry.source!.id, rating)}
            onShare={context.onShare ? (anchor) => context.onShare!(entry.source!.id, anchor) : undefined}
            onQuote={context.onQuote ? () => context.onQuote!(entry.source!) : undefined}
          /> : null}
          {entry.role === 'user' && entry.source ? <ActionBarPrimitive.Root className="wb-msg-actions wb-user-actions" autohide="never" data-pending={entry.optimistic || undefined}>
            <ActionBarPrimitive.Copy className="wb-msg-action" copiedDuration={1400} aria-label={t('workbench.copyInput')} title={t('workbench.copyInput')}><CopyIcon size={14} /></ActionBarPrimitive.Copy>
            {context.onReuse && userText && <button type="button" className="wb-reuse-input"
              onClick={() => context.onReuse?.(userText)}>{t('workbench.reuseInput')}</button>}
          </ActionBarPrimitive.Root> : null}
        </>}
      </article>
    </MessagePrimitive.Root>
  </PartContext.Provider>
}

export function ConversationThread({ messages, tools, pendingCallId, paused = false, selection, onShare, onShowQuestion, onOpenPage, onOpenDashboard, onRate, onReuse, onQuote }: {
  messages: ProjectedMessage[]
  tools: ConversationTool[]
  pendingCallId?: string
  paused?: boolean
  /** Ticking a question or an answer for a share. Absent while nothing is being selected. */
  selection?: {
    picked: Set<string>
    toggle: (unit: string) => void
  }
  /** Sharing starts on a message: the row's own icon, anchored where it was clicked. */
  onShare?: (messageId: string, anchor: HTMLElement) => void
  onShowQuestion?: () => void
  onOpenPage: (reference: string) => void
  onOpenDashboard?: OpenDashboard
  onRate: (messageId: string, rating: number) => void
  onReuse?: (text: string) => void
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

  // Consecutive messages of one half become one group. A summary belongs to no turn, so it stands
  // alone and is never a thing a share can pick.
  const groups = useMemo(() => {
    const runs: Group[] = []
    for (const entry of messages) {
      const turnId = entry.source?.turnId ?? entry.tool?.turnId
      const unit = turnId ? (entry.role === 'user' ? `q:${turnId}` : `a:${turnId}`) : null
      const last = runs[runs.length - 1]
      if (last && unit !== null && last.unit === unit) last.ids.push(entry.id)
      else runs.push({ key: entry.id, unit, ids: [entry.id] })
    }
    return runs.map((group) => {
      const segments: { key: string; evidence: boolean; ids: string[] }[] = []
      for (const id of group.ids) {
        const evidence = byId.get(id)?.kind === 'tool'
        const last = segments[segments.length - 1]
        if (evidence && last?.evidence) last.ids.push(id)
        else segments.push({ key: id, evidence, ids: [id] })
      }
      return { ...group, segments }
    })
  }, [messages, byId])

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
  const context = useMemo(() => ({ byId, components, tools, pendingCallId, paused, latest,
    onShare, onShowQuestion, onOpenPage, onOpenDashboard, onRate, onReuse, onQuote }),
  [byId, components, tools, pendingCallId, paused, latest, onShare, onShowQuestion, onOpenPage, onOpenDashboard, onRate, onReuse, onQuote])
  // The primitive is asked for one message at a time; a stable component is what keeps it from
  // remounting every row on every keystroke.
  const messageComponents = useMemo(() => ({ Message: GroupMessage }), [])

  return <GroupContext.Provider value={context}>
    <div className="wb-groups">
      {groups.map((group) => {
        const picking = Boolean(selection) && group.unit !== null
        const picked = picking && selection!.picked.has(group.unit!)
        return <section key={group.key} className="wb-group" data-selecting={picking || undefined}
          data-picked={picked || undefined}
          role="group"
          tabIndex={picking ? -1 : undefined}
          aria-label={picking ? t(group.unit!.startsWith('q:') ? 'shared.question' : 'shared.answer') : undefined}
          onKeyDown={picking ? (event) => {
            if (event.target === event.currentTarget && event.key === ' ') {
              event.preventDefault()
              selection!.toggle(group.unit!)
            }
          } : undefined}
          onClick={picking ? (event) => {
            // Picking a half must not take the message's own controls away, so a click that lands on
            // one of them is theirs: the group only answers clicks on the message itself.
            const target = event.target as HTMLElement
            if (target.closest('button, a, input, select, textarea, summary, label, [role="separator"], .wb-msg-actions, .wb-user-actions')) return
            selection!.toggle(group.unit!)
          } : undefined}>
          {picking ? <span className="wb-group-pick">
            <input type="checkbox" checked={picked} style={{ pointerEvents: 'auto' }}
              aria-label={t(group.unit!.startsWith('q:') ? 'shared.question' : 'shared.answer')}
              onChange={() => selection!.toggle(group.unit!)} />
          </span> : null}
          {group.segments.map((segment) => segment.evidence ? <div key={segment.key} className="wb-chat-evidence" role="group" aria-label={t('workbench.tool')}>
            {segment.ids.map((id) => <ThreadPrimitive.Unstable_MessageById key={id} messageId={id} components={messageComponents} />)}
          </div> : <ThreadPrimitive.Unstable_MessageById key={segment.key} messageId={segment.key} components={messageComponents} />)}
        </section>
      })}
    </div>
  </GroupContext.Provider>
}
