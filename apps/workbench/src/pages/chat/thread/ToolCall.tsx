import { useEffect, useId, useRef, useState } from 'react'
import { ArrowUpRightIcon, CheckIcon, ChevronRightIcon, CloseIcon, ClockIcon, QuestionIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import type { ChatMessage, ConversationTool } from '@console/types'
import ToolGlyph from './ToolGlyph'
import { ToolRequestView, ToolResultView, hasRequestView, hasToolView } from '../../../components/tools'

export type ToolState = 'pending' | 'ok' | 'failed' | 'awaiting_input' | 'cancelled' | 'interrupted' | 'unknown'

const states: ToolState[] = ['pending', 'ok', 'failed', 'awaiting_input', 'cancelled', 'interrupted']
const isState = (value: unknown): value is ToolState => typeof value === 'string' && states.includes(value as ToolState)
const record = (value: unknown): Record<string, unknown> => value !== null && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : {}
const textOf = (value: unknown): string | undefined => typeof value === 'string' && value.trim() ? value : undefined
const parsed = (value: unknown): unknown => {
  if (typeof value !== 'string') return value
  try {
    return JSON.parse(value)
  } catch {
    return value
  }
}

export function resolveToolState(message?: ChatMessage, tool?: ConversationTool, pendingCallId?: string | null): ToolState {
  const data: Record<string, unknown> = tool ? { ...tool } : {}
  const result = record(parsed(data.result ?? message?.content))
  const explicit = isState(data.status) ? data.status : isState(result.status) ? result.status : undefined
  if (explicit === 'cancelled' || explicit === 'interrupted' || explicit === 'failed') return explicit
  if (tool?.name === 'ask_user' && explicit === 'ok') return 'ok'
  const errorCode = textOf(data.errorCode) ?? message?.errorCode
  if (errorCode === 'cancelled' || errorCode === 'interrupted') return errorCode
  if (data.error || data.errorMessage || errorCode || result.error || result.ok === false || result.success === false) return 'failed'
  const callId = message?.toolCallId ?? textOf(data.callId) ?? textOf(data.id)
  if (pendingCallId && callId === pendingCallId) return 'awaiting_input'
  if (explicit) return explicit
  if (message?.status === 'streaming') return 'pending'
  if (message?.status === 'partial') return 'interrupted'
  if (result.ok === true || result.success === true) return 'ok'
  return 'unknown'
}

export function ToolStateBadge({ state, paused = false }: { state: ToolState; paused?: boolean }) {
  const { t } = useI18n()
  const previous = useRef(state)
  const [changed, setChanged] = useState(false)
  useEffect(() => {
    const settled = previous.current !== state && state === 'ok'
    previous.current = state
    setChanged(settled)
    if (!settled) return
    const timer = setTimeout(() => setChanged(false), 200)
    return () => clearTimeout(timer)
  }, [state])
  const label = state === 'pending' ? t('audit.statusRunning')
    : state === 'ok' ? t('audit.statusOk')
      : state === 'failed' ? t('audit.statusFailed')
        : state === 'awaiting_input' ? t('workbench.expandQuestion')
          : state === 'cancelled' ? t('audit.statusCancelled')
            : state === 'interrupted' ? t('workbench.stopped')
              : t('workbench.result')
  return (
    <span className="wb-call-state" data-state={state} data-state-changed={changed || undefined} title={label}>
      {state === 'ok' ? <CheckIcon size={12} aria-hidden="true" />
        : state === 'failed' || state === 'cancelled' || state === 'interrupted' ? <CloseIcon size={12} aria-hidden="true" />
          : state === 'awaiting_input' ? <QuestionIcon size={12} aria-hidden="true" />
            : state === 'pending' ? paused ? <ClockIcon size={12} aria-hidden="true" />
              : <span className="wb-call-activity" aria-hidden="true"><span /><span /><span /></span> : null}
      <span>{label}</span>
    </span>
  )
}

export interface ToolCallProps {
  message?: ChatMessage
  tool?: ConversationTool
  pendingCallId?: string | null
  paused?: boolean
  onShowQuestion?: () => void
  onOpenPage?: (slug: string) => void
  onOpenDocument?: (id: string) => void
  onOpenDashboard?: (id: string, groupId?: string | null) => void
}

export default function ToolCall({ message, tool, pendingCallId, paused = false, onShowQuestion, onOpenPage, onOpenDocument, onOpenDashboard }: ToolCallProps) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const panelId = useId()
  const data: Record<string, unknown> = tool ? { ...tool } : {}
  const call = message?.call
  const name = textOf(data.name) ?? call?.name
  const external = name?.startsWith('external_') ?? false
  const externalOperation = external ? /^external_(?:(.+)_)?[0-9a-f]{24,32}$/.exec(name ?? '')?.[1] : undefined
  const summaryValue = data.summary ?? call?.summary
  const summaryParts = Array.isArray(summaryValue)
    ? summaryValue.filter((value): value is string => typeof value === 'string')
    : [textOf(summaryValue) ?? '']
  const rawResult = tool ? tool.result : message?.role === 'tool_call' ? undefined : message?.content
  const result = record(parsed(rawResult))
  const documentId = external ? undefined : textOf(result.documentId) ?? textOf(record(data.artifact).documentId) ?? textOf(record(result.artifact).documentId)
  const slug = name?.startsWith('document_') ? textOf(result.slug) : undefined
  const openDocument = documentId && onOpenDocument ? () => onOpenDocument(documentId)
    : slug && onOpenPage ? () => onOpenPage(slug) : undefined
  const state = resolveToolState(message, tool, pendingCallId)
  const error = textOf(data.errorMessage) ?? textOf(data.error) ?? textOf(record(data.error).message)
    ?? textOf(result.error) ?? textOf(record(result.error).message) ?? textOf(data.errorCode) ?? message?.errorCode
  const observabilityLabel = name === 'prometheus_query' ? textOf(result.name) ?? t('prometheus.query') :
    name === 'prometheus_list' ? t('prometheus.connections') :
      name === 'prometheus_metrics' ? t('prometheus.metrics') : undefined
  const dashboardLabel = name === 'dashboard_list' || name === 'dashboard_read' || name === 'dashboard_create' || name === 'dashboard_update'
    ? t(`agents.tool.${name}`) : undefined
  const externalLabel = external ? externalOperation?.replaceAll('_', ' ') || t('externalTools.externalTool') : undefined
  const displayLabel = textOf(data.displayLabel) ?? observabilityLabel ?? dashboardLabel ?? externalLabel ?? (
    name === 'document_create' ? t('docs.new')
      : name === 'document_read' ? t('docs.title')
        : name === 'document_update' ? t('docs.modeEdit')
          : name === 'document_delete' ? t('docs.delete')
            : name === 'document_list' ? t('docs.landingTitle')
              : name === 'ask_user' || name === 'question' || name === 'ask_question' ? t('workbench.expandQuestion')
                : name ? name.replaceAll('_', ' ') : t('workbench.tool')
  )
  const request = data.arguments ?? call?.arguments
  // A view already says what happened; the raw payload is evidence, kept one click away.
  const hasView = hasToolView(name, result)
  const hasAsk = hasRequestView(name, request)

  return (
    <div className="wb-call" data-open={open || undefined} data-state={state}>
      <button type="button" className="wb-call-head" aria-expanded={open} aria-controls={panelId} onClick={() => setOpen(!open)}>
        <ChevronRightIcon size={13} className="wb-call-chevron" />
        <ToolGlyph name={textOf(data.icon) ?? call?.icon ?? (dashboardLabel ? 'dashboard' : external ? 'connector' : undefined)} />
        <span className="wb-call-name" title={displayLabel}>{displayLabel}</span>
        {summaryParts.map((part) =>
          part ? (
            <span className="wb-call-chip" key={part} title={part}>
              {part}
            </span>
          ) : null,
        )}
        <ToolStateBadge state={state} paused={paused} />
      </button>
      {state === 'failed' && error ? <p className="wb-call-error">{error}</p> : null}
      {name === 'ask_user' && state === 'awaiting_input' && onShowQuestion ? <button type="button" className="wb-call-open" onClick={onShowQuestion}>
        <QuestionIcon size={13} />{t('workbench.answerQuestion')}
      </button> : null}
      {name === 'ask_user' && state === 'ok' && rawResult !== undefined ? <div className="wb-call-response">
        <CheckIcon size={12} aria-hidden="true" /><span>{typeof rawResult === 'string' ? rawResult : pretty(rawResult)}</span>
      </div> : null}
      {open ? (
        <div id={panelId} className="wb-call-panel" data-flat={hasView || hasAsk || undefined}>
          {/* What was asked, and what came back: two accounts of one step, each in its own terms.
              When both are drawn, they are labelled — otherwise a request naming a slug and a result
              naming the same slug read as one list that repeats itself. */}
          {hasAsk && hasView ? <>
            <div className="tool-section" data-label={t('workbench.request')}>
              <ToolRequestView name={name} request={request} />
            </div>
            <div className="tool-section" data-label={t('workbench.result')}>
              <ToolResultView name={name} result={result} onOpenPage={onOpenPage} onOpenDashboard={onOpenDashboard} />
            </div>
          </> : <>
            <ToolRequestView name={name} request={request} />
            <ToolResultView name={name} result={result} onOpenPage={onOpenPage} onOpenDashboard={onOpenDashboard} />
          </>}
          {typeof result.nextPage === 'number' && result.nextPage > 0 ? <p className="tool-note">{t('tools.moreInChat')}</p> : null}
          {/* With a view, the payload is one folded line: the same statement and rows twice on screen
              is two accounts of one fact, and a reader has to work out which to believe. */}
          {hasView || hasAsk ? (
            request !== undefined || rawResult !== undefined ? (
              <details className="wb-call-details">
                <summary className="wb-call-label">{t('workbench.raw')}</summary>
                {request !== undefined ? <pre className="wb-call-pre">{pretty(request)}</pre> : null}
                {rawResult !== undefined ? <pre className="wb-call-pre">{pretty(rawResult)}</pre> : null}
              </details>
            ) : null
          ) : (
            <>
              {request !== undefined ? (
                <details className="wb-call-details">
                  <summary className="wb-call-label">{t('workbench.request')}</summary>
                  <pre className="wb-call-pre">{pretty(request)}</pre>
                </details>
              ) : null}
              {rawResult !== undefined ? (
                <details className="wb-call-details">
                  <summary className="wb-call-label">{t('workbench.result')}</summary>
                  <pre className="wb-call-pre">{pretty(rawResult)}</pre>
                </details>
              ) : null}
            </>
          )}
          {openDocument ? (
            <div className="wb-call-actions">
              <button type="button" className="wb-call-open" onClick={openDocument}>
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

const pretty = (value: unknown): string => {
  const payload = parsed(value)
  return typeof payload === 'string' ? payload : JSON.stringify(payload, null, 2) ?? ''
}
