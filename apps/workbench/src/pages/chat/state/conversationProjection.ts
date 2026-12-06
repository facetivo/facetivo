import type { AppendMessage, ThreadMessageLike } from '@assistant-ui/react'
import type { ChatMessage, ConversationTool } from '@console/types'
import type { ConversationState } from './conversationStore'
import { turnIsActive } from './conversationStore'
import { artifactAt, withoutMessageDashboard } from '../artifacts/artifactReference'

type Part = Exclude<ThreadMessageLike['content'], string>[number]
export interface ProjectedMessage extends ThreadMessageLike {
  id: string
  source?: ChatMessage
  tool?: ConversationTool
  summary?: string
  actionable: boolean
  optimistic?: boolean
}

export function toolMessage(tool: ConversationTool, source?: ChatMessage): ChatMessage {
  return {
    modelId: '', provider: '', reasoningEffort: '', contextWindow: 0,
    usage: { promptTokens: 0, completionTokens: 0, cachedTokens: 0, cacheWriteTokens: 0 },
    feedback: 0, ...source,
    id: source?.id ?? `tool:${tool.id}`, conversationId: tool.conversationId, turnId: tool.turnId,
    role: 'tool_result', seq: source?.seq ?? 0, toolCallId: tool.id, content: tool.result ?? '',
    call: { ...source?.call, name: tool.name, arguments: tool.arguments },
    status: tool.status === 'pending' || tool.status === 'awaiting_input' ? 'streaming' : 'complete',
    errorCode: tool.errorCode, version: tool.version, createdAt: tool.createdAt,
  }
}

function toolPart(tool: ConversationTool): Part {
  return {
    type: 'tool-call', toolCallId: tool.id, toolName: tool.name, argsText: tool.arguments,
    result: tool.status === 'pending' || tool.status === 'awaiting_input' ? undefined : tool.result ?? '',
    isError: ['failed', 'cancelled', 'interrupted'].includes(tool.status),
    ...(tool.status === 'awaiting_input' ? { interrupt: { type: 'human' as const, payload: { callId: tool.id } } } : {}),
  }
}

function toolStatus(tool: ConversationTool): ThreadMessageLike['status'] {
  switch (tool.status) {
    case 'pending': return { type: 'running' }
    case 'awaiting_input': return { type: 'requires-action', reason: 'interrupt' }
    case 'cancelled': return { type: 'incomplete', reason: 'cancelled' }
    case 'failed': case 'interrupted': return { type: 'incomplete', reason: 'error' }
    case 'ok': return { type: 'complete', reason: 'stop' }
  }
}

function legacyTool(row: ChatMessage, result: ChatMessage | undefined, pendingCallId?: string): ConversationTool {
  const id = row.toolCallId || row.id
  const output = result ?? (row.role === 'tool' || row.role === 'tool_result' ? row : undefined)
  let status: ConversationTool['status'] = output && output.status !== 'streaming' ? 'ok' : 'pending'
  let payload: Record<string, unknown> = {}
  try {
    const value: unknown = JSON.parse(output?.content ?? 'null')
    if (value && typeof value === 'object' && !Array.isArray(value)) payload = value as Record<string, unknown>
  } catch {}
  const states: ConversationTool['status'][] = ['pending', 'ok', 'failed', 'awaiting_input', 'cancelled', 'interrupted']
  const explicit = states.find((state) => state === payload.status)
  if (explicit) status = explicit
  const errorCode = output?.errorCode ?? row.errorCode
  if (errorCode === 'cancelled' || errorCode === 'interrupted') status = errorCode
  else if (errorCode || payload.error || payload.ok === false || payload.success === false) status = 'failed'
  else if (output?.status === 'partial') status = 'interrupted'
  else if (pendingCallId === id) status = 'awaiting_input'
  const call = row.call ?? output?.call
  return {
    id, conversationId: row.conversationId, turnId: row.turnId,
    name: call?.name ?? 'tool', arguments: call?.arguments ?? row.content,
    result: output?.content, status, errorCode,
    version: output?.version ?? row.version, createdAt: row.createdAt,
  }
}

function metadata(source: ChatMessage): ThreadMessageLike['metadata'] {
  return {
    runId: source.turnId,
    custom: { sourceId: source.id, stepIndex: source.stepIndex, source },
    ...(source.feedback ? { submittedFeedback: { type: source.feedback > 0 ? 'positive' : 'negative' } } : {}),
  }
}

export function projectConversation(state: Pick<ConversationState, 'snapshot' | 'optimistic' | 'userMessageKeys'>): ProjectedMessage[] {
  const snapshot = state.snapshot
  if (!snapshot) return state.optimistic ? [projectUser(state.optimistic, true)] : []
  const rows = [...snapshot.items].sort((a, b) => a.seq - b.seq)
  const tools = new Map(snapshot.tools.map((tool) => {
    const result = rows.find((row) => row.id === tool.resultMessageId ||
      (row.role === 'tool_result' && row.toolCallId === tool.id))
    return [tool.id, result ? { ...tool, result: result.content } : tool]
  }))
  const calls = new Map<string, ChatMessage>()
  const results = new Map<string, ChatMessage>()
  for (const row of rows) {
    if (row.role === 'tool_call') calls.set(row.toolCallId || row.id, row)
    if (row.role === 'tool_result' || row.role === 'tool') results.set(row.toolCallId || row.id, row)
  }
  const newestSummary = [...rows].reverse().find((row) => row.replacesThrough)
  const emitted = new Set<string>()
  const projected: ProjectedMessage[] = []
  const lastReply = new Map<string, string>()
  let legacyTurn = ''
  for (const row of rows) {
    if (row.replacesThrough) continue
    if (row.role === 'user') legacyTurn = row.id
    if (row.role === 'assistant' && row.content.trim()) lastReply.set(row.turnId ?? legacyTurn, row.id)
  }
  legacyTurn = ''
  for (const row of rows) {
    if (row.replacesThrough) {
      if (row.id === newestSummary?.id) projected.push({
        id: row.id, role: 'system', content: [{ type: 'text', id: `${row.id}:text`, text: row.content }],
        source: row, summary: row.content, actionable: false, createdAt: new Date(row.createdAt), metadata: metadata(row),
      })
      continue
    }
    if (row.role === 'user') {
      legacyTurn = row.id
      projected.push(projectUser(row, false, state.userMessageKeys?.[row.id]))
      continue
    }
    const parts: Part[] = []
    let projectedId = row.id
    let tool: ConversationTool | undefined
    if (row.role === 'reasoning') {
      if (row.content) parts.push({ type: 'reasoning', id: `${row.id}:reasoning`, text: row.content })
    } else if (row.role === 'assistant') {
      if (row.reasoning) parts.push({ type: 'reasoning', id: `${row.id}:reasoning`, text: row.reasoning })
      if (row.content) parts.push({ type: 'text', id: `${row.id}:text`, text: row.content })
    } else {
      const id = row.toolCallId || row.id
      if (emitted.has(id) || ((row.role === 'tool_result' || row.role === 'tool') && calls.has(id))) continue
      tool = tools.get(id) ?? legacyTool(row, results.get(id), snapshot.pending?.id)
      emitted.add(id)
      projectedId = `tool:${id}`
      parts.push(toolPart(tool))
    }
    if (!parts.length) continue
    const active = row.turnId ? row.turnId === snapshot.turn?.id && turnIsActive(snapshot.turn)
      : turnIsActive(snapshot.turn) && row.seq >= (rows.find((one) => one.id === snapshot.turn?.userMessageId)?.seq ?? Infinity)
    const resultCall = results.get(row.toolCallId || row.id)?.call
    const source = !row.call && resultCall ? { ...row, call: resultCall } : row
    projected.push({
      id: projectedId, role: 'assistant', content: parts, source, tool,
      createdAt: new Date(row.createdAt),
      status: tool ? toolStatus(tool) : row.status === 'streaming' && active ? { type: 'running' }
        : row.status === 'partial' || row.status === 'streaming' ? { type: 'incomplete', reason: 'error' }
        : { type: 'complete', reason: 'stop' },
      actionable: row.role === 'assistant' && Boolean(row.content.trim()) && !active &&
        row.status === 'complete' && lastReply.get(row.turnId ?? legacyTurn) === row.id,
      metadata: metadata(source),
    })
  }
  for (const tool of snapshot.tools) {
    if (emitted.has(tool.id)) continue
    const resolved = tools.get(tool.id) ?? tool
    const entry: ProjectedMessage = {
      id: `tool:${tool.id}`, role: 'assistant', content: [toolPart(resolved)], tool: resolved, actionable: false,
      createdAt: new Date(tool.createdAt), metadata: { runId: tool.turnId, custom: { tool } }, status: toolStatus(tool),
    }
    const next = projected.findIndex((row) => (row.createdAt?.getTime() ?? 0) > entry.createdAt!.getTime())
    if (next < 0) projected.push(entry)
    else projected.splice(next, 0, entry)
  }
  if (newestSummary) {
    const index = projected.findIndex((row) => row.id === newestSummary.id)
    const [seam] = projected.splice(index, 1)
    const after = projected.findIndex((row) => (row.source?.seq ?? Infinity) > newestSummary.replacesThrough!)
    projected.splice(after < 0 ? projected.length : after, 0, seam)
  }
  if (state.optimistic && !rows.some((row) => row.id === state.optimistic!.id)) projected.push(projectUser(state.optimistic, true))
  return projected
}

function projectUser(source: ChatMessage, optimistic = false, id = source.id): ProjectedMessage {
  return {
    id, role: 'user', content: [{ type: 'text', id: `${id}:text`, text: withoutMessageDashboard(source.content) }],
    createdAt: new Date(source.createdAt), source, actionable: false, optimistic,
    metadata: { ...metadata(source), isOptimistic: optimistic },
  }
}

export const convertProjectedMessage = (message: ProjectedMessage): ThreadMessageLike => message

export function submissionText(message: Pick<AppendMessage, 'content'> & Partial<Pick<AppendMessage, 'metadata'>>): string {
  const content = message.content.filter((part) => part.type === 'text').map((part) => part.text).join('\n')
  const value: unknown = message.metadata?.custom?.quote
  if (!value || typeof value !== 'object' || !('text' in value) || typeof value.text !== 'string' || !value.text.trim()) return content
  return `${value.text.split(/\r?\n/).map((line) => `> ${line}`).join('\n')}\n\n${content}`
}

export function documentArtifactId(result?: string): string | null {
  if (!result) return null
  try {
    const payload = JSON.parse(result) as {
      documentId?: unknown
      artifact?: { documentId?: unknown; id?: unknown; ref?: unknown }
    }
    const artifact = payload.artifact
    const ref = artifact?.ref
    const nested = ref && typeof ref === 'object' ? ref as { documentId?: unknown; id?: unknown } : null
    const id = [payload.documentId, artifact?.documentId, nested?.documentId, nested?.id, ref, artifact?.id]
      .find((value) => typeof value === 'string' && value.trim())
    return typeof id === 'string' ? id : null
  } catch { return null }
}

export function dashboardArtifact(tool?: Pick<ConversationTool, 'name' | 'status' | 'result'>) {
  if (tool?.status !== 'ok' || !['dashboard_create', 'dashboard_update'].includes(tool.name) || !tool.result) return null
  try {
    const payload = JSON.parse(tool.result) as { dashboardId?: unknown; groupId?: unknown }
    const artifact = typeof payload.dashboardId === 'string' ? artifactAt(`dashboard:${payload.dashboardId}`) : null
    const groupId = payload.groupId === null || typeof payload.groupId === 'string' ? payload.groupId : undefined
    return artifact ? { artifact, groupId } : null
  } catch { return null }
}
