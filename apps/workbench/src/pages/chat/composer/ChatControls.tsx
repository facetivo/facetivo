import { useCallback, useEffect, useId, useRef, useState, type CSSProperties, type KeyboardEvent as ReactKeyboardEvent, type RefObject } from 'react'
import { createPortal } from 'react-dom'
import { CheckIcon, ChevronDownIcon, ChevronUpIcon, SparklesIcon } from '@console/components/icons'
import { Button } from '@console/components/ui'
import AgentGlyph from '../../../components/agents/AgentGlyph'
import { useI18n } from '@console/i18n'
import type { Agent, PendingQuestion, ProviderModel, ReasoningEffort } from '@console/types'

export interface ModelChoice {
  providerId: string
  providerName: string
  model: ProviderModel
}

export function usePickerPopover(widthRem = 20, verticalAnchor?: RefObject<HTMLElement | null>) {
  const [open, setOpen] = useState(false)
  const trigger = useRef<HTMLButtonElement>(null)
  const panel = useRef<HTMLDivElement>(null)
  const panelId = useId()
  const [anchor, setAnchor] = useState<CSSProperties | null>(null)
  const close = useCallback(() => { setOpen(false); trigger.current?.focus() }, [])
  const positioned = open && anchor !== null
  useEffect(() => {
    if (!open) return
    const container = verticalAnchor?.current
    const place = () => {
      const rect = trigger.current?.getBoundingClientRect()
      if (!rect) return
      const bounds = container?.getBoundingClientRect() ?? rect
      const viewport = window.visualViewport
      const left = viewport?.offsetLeft ?? 0
      const top = viewport?.offsetTop ?? 0
      const right = left + (viewport?.width ?? window.innerWidth)
      const bottom = top + (viewport?.height ?? window.innerHeight)
      const fontSize = parseFloat(getComputedStyle(document.documentElement).fontSize) || 16
      const width = Math.max(0, Math.min(widthRem * fontSize, right - left - 16))
      // Keep the composer visible while there is space for the picker, including with the mobile keyboard.
      const vertical = Math.max(bounds.top - top, bottom - bounds.bottom) < 9 * fontSize ? rect : bounds
      const above = vertical.top - top > bottom - vertical.bottom
      const edge = above ? Math.min(bottom - 8, Math.max(top + 8, vertical.top - 6))
        : Math.max(top + 8, Math.min(bottom - 8, vertical.bottom + 6))
      setAnchor({ width, left: Math.max(left + 8, Math.min(rect.left, right - width - 8)),
        ...(above ? { bottom: window.innerHeight - edge } : { top: edge }),
        maxHeight: Math.max(0, Math.min(24 * fontSize, above ? edge - top - 8 : bottom - edge - 8)) })
    }
    const escape = (event: KeyboardEvent) => { if (event.key === 'Escape') { event.preventDefault(); close() } }
    place()
    const observer = container && typeof ResizeObserver !== 'undefined' ? new ResizeObserver(place) : undefined
    if (container) observer?.observe(container)
    window.addEventListener('resize', place)
    window.addEventListener('scroll', place, true)
    window.addEventListener('keydown', escape)
    window.visualViewport?.addEventListener('resize', place)
    window.visualViewport?.addEventListener('scroll', place)
    return () => {
      observer?.disconnect()
      window.removeEventListener('resize', place)
      window.removeEventListener('scroll', place, true)
      window.removeEventListener('keydown', escape)
      window.visualViewport?.removeEventListener('resize', place)
      window.visualViewport?.removeEventListener('scroll', place)
    }
  }, [open, close, widthRem, verticalAnchor])
  useEffect(() => {
    if (!positioned) return
    const control = panel.current?.querySelector<HTMLElement>('[data-picker-focus]')
      ?? panel.current?.querySelector<HTMLButtonElement>('button[aria-pressed="true"]:not(:disabled)')
      ?? panel.current?.querySelector<HTMLButtonElement>('button:not(:disabled)')
    control?.focus()
  }, [positioned])
  const onKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    const controls = [...event.currentTarget.querySelectorAll<HTMLElement>('button:not(:disabled), select:not(:disabled), input:not(:disabled)')]
      .filter((control) => control.tabIndex >= 0 && !control.closest('[hidden]'))
    const index = controls.indexOf(document.activeElement as HTMLElement)
    if (event.key === 'Tab' && controls.length) {
      if (event.shiftKey && index === 0 || !event.shiftKey && index === controls.length - 1) {
        event.preventDefault()
        controls[event.shiftKey ? controls.length - 1 : 0]?.focus()
      }
    } else if (controls.length && (event.key === 'ArrowDown' || event.key === 'ArrowUp') && event.target instanceof HTMLButtonElement) {
      event.preventDefault()
      controls[(index + (event.key === 'ArrowDown' ? 1 : -1) + controls.length) % controls.length]?.focus()
    }
  }
  return { open, setOpen, trigger, panel, panelId, anchor, close, onKeyDown }
}

// Which agent a new thread starts from, or none. Only the first message has to say: the choice is
// copied into the conversation at creation, so a later edit to the agent never changes this thread.
export function AgentPicker({ agents, current, disabled, onPick, more }: {
  agents: Agent[]
  current: Agent | null
  disabled: boolean
  onPick: (agent: Agent | null) => void
  more?: { loading: boolean; load: () => void }
}) {
  const { t, locale } = useI18n()
  const { open, setOpen, trigger, panel, panelId, anchor, close, onKeyDown } = usePickerPopover()
  if (!agents.length) return null
  const label = current ? localized(current.name, current.defaultLocale, locale) : t('workbench.defaultAgent')
  const options = <div className="wb-popover-group">
    <button type="button" className="wb-popover-row" disabled={disabled} aria-pressed={!current} onClick={() => { onPick(null); close() }}>
      <span className="wb-popover-row-text"><span className="wb-popover-row-title">{t('workbench.defaultAgent')}</span>
        <span className="wb-popover-row-meta">{t('workbench.defaultAgentHint')}</span></span>
      {current ? null : <CheckIcon size={14} />}
    </button>
    {agents.map((agent) => <button type="button" key={agent.id} className="wb-popover-row" disabled={disabled} aria-pressed={current?.id === agent.id}
      onClick={() => { onPick(agent); close() }}>
      <span className="wb-popover-row-text"><span className="wb-popover-row-title">{localized(agent.name, agent.defaultLocale, locale)}</span>
        <span className="wb-popover-row-meta">{localized(agent.description, agent.defaultLocale, locale)}</span></span>
      {current?.id === agent.id ? <CheckIcon size={14} /> : null}
    </button>)}
    {more ? <Button type="button" size="sm" disabled={disabled} loading={more.loading} onClick={more.load}>{t('common.loadMore')}</Button> : null}
  </div>
  return <div className="wb-picker">
    <button type="button" ref={trigger} className="wb-picker-trigger" disabled={disabled} title={label}
      aria-label={`${t('workbench.agent')}: ${label}`} aria-controls={open ? panelId : undefined}
      aria-haspopup="dialog" aria-expanded={open} onClick={() => setOpen(!open)}>
      <AgentGlyph icon={current?.icon} size={16} />
      <span className="wb-picker-label">{label}</span>
      <ChevronDownIcon size={14} />
    </button>
    {open && anchor ? createPortal(<>
      <button type="button" className="wb-popover-scrim" aria-label={t('common.close')} onClick={close} />
      <div ref={panel} id={panelId} className="wb-popover wb-content-chat" style={anchor} role="dialog" aria-modal="true"
        aria-label={t('workbench.agent')} onKeyDown={onKeyDown}>
        {options}
      </div>
    </>, document.body) : null}
  </div>
}

function localized(text: Record<string, string>, fallback: string, locale: string): string {
  return text[locale] || text[fallback] || Object.values(text)[0] || ''
}

export function ModelPicker({ choices, current, fallbackLabel, contextWindow, effort, disabled, onPick }: {
  choices: ModelChoice[]
  current: ModelChoice | null
  fallbackLabel?: string
  contextWindow: number
  effort: ReasoningEffort
  disabled: boolean
  onPick: (choice: ModelChoice, contextWindow: number, effort: ReasoningEffort) => void
}) {
  const { t } = useI18n()
  const { open, setOpen, trigger, panel, panelId, anchor, close, onKeyDown } = usePickerPopover()
  const groups = new Map<string, ModelChoice[]>()
  for (const choice of choices) groups.set(choice.providerId, [...(groups.get(choice.providerId) ?? []), choice])
  const model = current?.model
  const label = model?.displayName || model?.id || fallbackLabel || t('workbench.chooseModel')
  const options = <>
    {[...groups].map(([id, items]) => <div className="wb-popover-group" key={id}>
      <div className="wb-popover-group-label">{items[0].providerName}</div>
      {items.map((choice) => <button type="button" key={choice.model.id} className="wb-popover-row"
        aria-pressed={current?.providerId === id && current.model.id === choice.model.id} disabled={disabled}
        onClick={() => { onPick(choice, choice.model.contextWindows.at(-1)?.value ?? 0, choice.model.reasoningEfforts[0] ?? ''); close() }}>
        <span className="wb-popover-row-text"><span className="wb-popover-row-title">{choice.model.displayName || choice.model.id}</span>
          <span className="wb-popover-row-meta">{choice.model.contextWindows.at(-1)?.label}</span></span>
        {current?.providerId === id && current.model.id === choice.model.id ? <CheckIcon size={14} /> : null}
      </button>)}
    </div>)}
    {model && current ? <div className="wb-popover-fields">
      {model.contextWindows.length ? <label className="wb-popover-field">
        <span>{t('workbench.context')}</span>
        <select value={contextWindow} disabled={disabled} onChange={(event) => onPick(current, Number(event.target.value), effort)}>
          {model.contextWindows.map((option) => <option key={option.value} value={option.value}>{option.label || option.value}</option>)}
        </select>
      </label> : null}
      {model.reasoningEfforts.length ? <label className="wb-popover-field">
        <span>{t('workbench.effort')}</span>
        <select value={effort} disabled={disabled} onChange={(event) => onPick(current, contextWindow, event.target.value as ReasoningEffort)}>
          {model.reasoningEfforts.map((value) => <option key={value} value={value}>{value}</option>)}
        </select>
      </label> : null}
    </div> : null}
  </>
  return <div className="wb-picker">
    <button type="button" ref={trigger} className="wb-picker-trigger" disabled={disabled || !choices.length} title={label}
      aria-label={`${t('workbench.model')}: ${label}`}
      aria-controls={open ? panelId : undefined} aria-haspopup="dialog" aria-expanded={open} onClick={() => setOpen(!open)}>
      <SparklesIcon size={16} />
      <span className="wb-picker-label">{label}</span>
      <ChevronDownIcon size={14} />
    </button>
    {open && anchor ? createPortal(<>
      <button type="button" className="wb-popover-scrim" aria-label={t('common.close')} onClick={close} />
      <div ref={panel} id={panelId} className="wb-popover wb-content-chat" style={anchor} role="dialog" aria-modal="true"
        aria-label={t('workbench.model')} onKeyDown={onKeyDown}>
        {options}
      </div>
    </>, document.body) : null}
  </div>
}

function validQuestionChoices(question: PendingQuestion, selected: string[]): string[] {
  const labels = new Set(selected)
  const allowed = [...new Set((question.options ?? []).map((option) => option.label))]
    .filter((label) => labels.has(label))
  return question.multiple ? allowed : allowed.slice(0, 1)
}

export function toggleQuestionChoice(question: PendingQuestion, selected: string[], label: string): string[] {
  const current = validQuestionChoices(question, selected)
  if (!(question.options ?? []).some((option) => option.label === label)) return current
  if (!question.multiple) return [label]
  return validQuestionChoices(question, current.includes(label)
    ? current.filter((choice) => choice !== label) : [...current, label])
}

export function questionAnswer(question: PendingQuestion, selected: string[], own: string): string {
  const text = own.trim()
  if (!question.multiple && text) return text
  return [...validQuestionChoices(question, selected), text].filter(Boolean).join('\n')
}

export function questionDraftKey(scope: string, question: PendingQuestion): string {
  return `facetivo.chat.question:${scope}:${question.turnId ?? 'legacy'}:${question.id}:${question.version ?? 0}`
}

export function readQuestionDraft(scope: string | undefined, question: PendingQuestion): { selected: string[]; own: string } {
  const empty = { selected: [], own: '' }
  if (!scope || typeof sessionStorage === 'undefined') return empty
  try {
    const raw = sessionStorage.getItem(questionDraftKey(scope, question))
    if (!raw) return empty
    const draft: unknown = JSON.parse(raw)
    if (!draft || typeof draft !== 'object' || Array.isArray(draft)) return empty
    const value = draft as { selected?: unknown; own?: unknown }
    const own = typeof value.own === 'string' ? value.own : ''
    const selected = validQuestionChoices(question, Array.isArray(value.selected)
      ? value.selected.filter((label): label is string => typeof label === 'string') : [])
    return { selected: !question.multiple && own.trim() ? [] : selected, own }
  } catch {
    return empty
  }
}

export function QuestionPanel({ question, busy, onAnswer, onSkip, scope, phase = 'ready', request = null,
  error, onRetry, onCancel, onReconnect, reveal = 0, cancelling = false }: {
  question: PendingQuestion
  busy: boolean
  onAnswer: (answer: string) => void
  onSkip: () => void
  scope?: string
  phase?: 'ready' | 'submitting' | 'unconfirmed' | 'rejected'
  request?: { action: 'answer' | 'skip'; content?: string } | null
  error?: string
  onRetry?: () => void
  onCancel?: () => void
  onReconnect?: () => void
  reveal?: number
  cancelling?: boolean
}) {
  const { t } = useI18n()
  const id = useId()
  const input = useRef<HTMLTextAreaElement>(null)
  const reopen = useRef<HTMLButtonElement>(null)
  const [hidden, setHidden] = useState(false)
  const draftKey = questionDraftKey(scope ?? '', question)
  const [draft, setDraft] = useState<{ key: string; selected: string[]; own: string } | null>(null)
  const checked = validQuestionChoices(question, draft?.key === draftKey ? draft.selected : [])
  const own = draft?.key === draftKey ? draft.own : ''
  const options = question.options ?? []
  const canEdit = !busy && (phase === 'ready' || phase === 'rejected')
  const answer = questionAnswer(question, checked, own)
  const status = t(cancelling ? 'workbench.questionCancelling' : phase === 'submitting' ? 'workbench.questionSubmitting'
    : phase === 'unconfirmed' ? 'workbench.questionUnconfirmed'
      : phase === 'rejected' ? 'workbench.questionRejected' : 'workbench.questionWaiting')

  useEffect(() => {
    setDraft((previous) => previous?.key === draftKey ? previous
      : { key: draftKey, ...readQuestionDraft(scope, question) })
  }, [draftKey, scope, question])

  const updateDraft = (selected: string[], own: string) => {
    const next = { selected, own }
    setDraft({ key: draftKey, ...next })
    if (!scope) return
    try { sessionStorage.setItem(draftKey, JSON.stringify(next)) } catch {}
  }

  useEffect(() => { setHidden(false) }, [draftKey, reveal])

  useEffect(() => {
    if (hidden) reopen.current?.focus({ preventScroll: true })
    else if (canEdit) input.current?.focus({ preventScroll: true })
  }, [hidden, canEdit, draftKey])

  if (hidden) return <div className="wb-option-band" data-collapsed="true" data-state={phase}>
    <button ref={reopen} type="button" className="wb-option-reopen" aria-expanded={false} aria-controls={`${id}-form`}
      onClick={() => setHidden(false)}>
      <ChevronUpIcon size={15} />{t('workbench.expandQuestion')}
      <span className="wb-option-status" role="status" aria-live="polite" aria-atomic="true">{status}</span>
    </button>
  </div>

  return <div className="wb-option-band" data-state={phase}>
    <form id={`${id}-form`} className="wb-option-list" data-state={phase} aria-labelledby={`${id}-head`}
      aria-describedby={`${id}-status${options.length ? ` ${id}-selection` : ''}`}
      aria-busy={phase === 'submitting'} onSubmit={(event) => {
        event.preventDefault()
        if (canEdit && answer) onAnswer(answer)
      }} onKeyDown={(event) => {
        if (event.key === 'Escape' && !event.nativeEvent.isComposing) {
          event.preventDefault()
          event.stopPropagation()
          setHidden(true)
        }
      }}>
      <div className="wb-option-top">
        <p id={`${id}-head`} className="wb-option-head">{question.question}</p>
        <button type="button" className="wb-option-hide" aria-label={t('workbench.collapseQuestion')}
          aria-expanded={true} aria-controls={`${id}-form`} onClick={() => setHidden(true)}>
          <ChevronDownIcon size={15} />
        </button>
      </div>
      <p id={`${id}-status`} className="wb-option-status" role="status" aria-live="polite" aria-atomic="true">{status}</p>
      {error ? <p className="wb-option-status" role="alert">{error}</p> : null}
      {request ? <blockquote className="wb-option-receipt">
        <p>{t('workbench.questionOriginalAnswer')}</p>
        <p style={{ whiteSpace: 'pre-wrap' }}>{request.action === 'skip' ? t('workbench.skip') : request.content ?? ''}</p>
      </blockquote> : null}
      {options.length ? <p id={`${id}-selection`} className="wb-option-status">
        {t(question.multiple ? 'workbench.questionSelectMany' : 'workbench.questionSelectOne')}
      </p> : null}
      {options.length ? <div className="wb-option-choices">{options.map((option, index) => <label className="wb-option-row" key={option.label}
        data-selected={checked.includes(option.label) || undefined}>
        <input className="wb-option-choice" type={question.multiple ? 'checkbox' : 'radio'} name={`${id}-choice`}
          value={option.label} checked={checked.includes(option.label)} disabled={!canEdit}
          aria-labelledby={`${id}-option-${index}`}
          aria-describedby={option.description ? `${id}-description-${index}` : undefined} onChange={() => {
            updateDraft(toggleQuestionChoice(question, checked, option.label), question.multiple ? own : '')
          }} />
        <span className="wb-option-text">
          <span id={`${id}-option-${index}`} className="wb-option-label">{option.label}</span>
          {option.description ? <span id={`${id}-description-${index}`} className="wb-option-desc">{option.description}</span> : null}
        </span>
      </label>)}</div> : null}
      <div className="wb-option-write">
        <label className="wb-option-label" htmlFor={`${id}-answer`}>{t('workbench.questionAnswerLabel')}</label>
        <textarea ref={input} id={`${id}-answer`} className="wb-option-input" rows={3} value={own} disabled={!canEdit}
          placeholder={t('workbench.answerOwn')} onChange={(event) => {
            const value = event.target.value
            updateDraft(!question.multiple && value.trim() ? [] : checked, value)
          }} onKeyDown={(event) => {
            if (event.key === 'Enter' && (event.ctrlKey || event.metaKey) && !event.nativeEvent.isComposing) {
              event.preventDefault()
              if (canEdit && answer) event.currentTarget.form?.requestSubmit()
            }
          }} />
        {scope ? <p className="wb-option-status">{t('workbench.questionDraftHint')}</p> : null}
      </div>
      <div className="wb-option-footer">
        <span className="wb-option-count">{options.length && question.multiple
          ? t('workbench.selectedOf', { count: checked.length, total: options.length }) : ''}</span>
        <div className="wb-option-actions">
          {onReconnect ? <button type="button" className="wb-option-skip" disabled={phase === 'submitting'}
            onClick={onReconnect}>{t('workbench.loadRetry')}</button> : null}
          {onRetry && request && (phase === 'unconfirmed' || phase === 'rejected')
            ? <button type="button" className="wb-option-confirm" disabled={busy}
              onClick={onRetry}>{t('workbench.retryAnswer')}</button> : null}
          {onCancel ? <button type="button" className="wb-option-skip" disabled={cancelling}
            onClick={onCancel}>{t('workbench.cancelExecution')}</button> : null}
          <button type="button" className="wb-option-skip" disabled={!canEdit} onClick={onSkip}>{t('workbench.skip')}</button>
          <button type="submit" className="wb-option-confirm" disabled={!canEdit || !answer}>{t('workbench.confirm')}</button>
        </div>
      </div>
    </form>
  </div>
}
