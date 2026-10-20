import { useEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Avatar, IconButton, Menu, Spinner } from '@console/components/ui'
import {
  CheckIcon,
  ChevronDownIcon,
  ChevronLeftIcon,
  ChevronRightIcon,
  LogOutIcon,
  MaximizeIcon,
  MinimizeIcon,
  PanelRightIcon,
  PlusIcon,
  SendIcon,
  StopIcon,
  TrashIcon,
  WorkbenchIcon,
} from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { api } from '@console/lib/api'
import { streamReply } from '../stream'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'
import type { Conversation, ProviderModel, ReasoningEffort } from '@console/types'

// The panel drags like LibreChat's resizable column (25rem of content, at most 70%
// of the split). Its expand control is the fullscreen one from the artifacts header:
// the panel then takes the whole chat column instead of a share of it.
const ARTIFACTS_MIN_WIDTH = 400
const ARTIFACTS_WIDTH_RATIO = 0.7

interface ModelChoice {
  providerId: string
  providerName: string
  model: ProviderModel
}

const choiceKey = (providerId: string, modelId: string) => `${providerId}::${modelId}`

export function WorkbenchPage() {
  const { t, errorText } = useI18n()
  const { can, user, logout } = useAuth()
  const { push } = useToast()
  const queryClient = useQueryClient()

  const [activeId, setActiveId] = useState<string | null>(null)
  const [draft, setDraft] = useState('')
  const [titleDraft, setTitleDraft] = useState('')
  const [streaming, setStreaming] = useState('')
  const [sending, setSending] = useState(false)
  const [stopping, setStopping] = useState(false)
  const [navCollapsed, setNavCollapsed] = useState(false)
  const [artifactsOpen, setArtifactsOpen] = useState(false)
  const [artifactsExpanded, setArtifactsExpanded] = useState(false)
  const [artifactsWidth, setArtifactsWidth] = useState(480)
  const [composerHeight, setComposerHeight] = useState<number | null>(null)
  // A new chat is a blank page that owns no row yet: the model is picked before the
  // first message and only then does the conversation exist, the way LibreChat's
  // `/c/new` behaves.
  const [draftModel, setDraftModel] = useState<ModelChoice | null>(null)
  const [draftContext, setDraftContext] = useState(0)
  const [draftEffort, setDraftEffort] = useState<ReasoningEffort>('')
  const [pickerOpen, setPickerOpen] = useState(false)
  const scrollRef = useRef<HTMLDivElement>(null)
  const composerRef = useRef<HTMLTextAreaElement>(null)
  const composerBoxRef = useRef<HTMLDivElement>(null)
  const abortRef = useRef<AbortController | null>(null)
  const shellRef = useRef<HTMLDivElement>(null)
  const navRef = useRef<HTMLDivElement>(null)

  // The panel's share is measured against the chat column's parent, not the window:
  // the sidebar is not part of the split, so 70% of the whole window would starve
  // the thread.
  const widestArtifacts = () => {
    const shell = shellRef.current?.clientWidth ?? window.innerWidth
    const nav = navRef.current?.offsetWidth ?? 0
    const group = Math.max(ARTIFACTS_MIN_WIDTH, shell - nav)
    return Math.max(ARTIFACTS_MIN_WIDTH, Math.round(group * ARTIFACTS_WIDTH_RATIO))
  }

  // The handle sits between the thread and the panel, so dragging left grows the
  // panel — the same direction react-resizable-panels reports for this column.
  const resizeArtifacts = (event: React.PointerEvent<HTMLDivElement>) => {
    event.preventDefault()
    const startX = event.clientX
    const startWidth = artifactsWidth
    const widest = widestArtifacts()

    const onMove = (move: PointerEvent) => {
      setArtifactsWidth(Math.min(widest, Math.max(ARTIFACTS_MIN_WIDTH, startWidth + startX - move.clientX)))
    }
    const onUp = () => {
      document.body.style.userSelect = ''
      window.removeEventListener('pointermove', onMove)
      window.removeEventListener('pointerup', onUp)
    }

    document.body.style.userSelect = 'none'
    window.addEventListener('pointermove', onMove)
    window.addEventListener('pointerup', onUp)
  }

  // Dragging the grip up grows the composer. Below 96px the text has nowhere to go;
  // past 60% of the window the transcript disappears, which is not a chat layout.
  const resizeComposer = (event: React.PointerEvent<HTMLDivElement>) => {
    event.preventDefault()
    const startY = event.clientY
    const startHeight = composerBoxRef.current?.offsetHeight ?? 0
    const tallest = Math.round(window.innerHeight * 0.6)

    const onMove = (move: PointerEvent) => {
      setComposerHeight(Math.min(tallest, Math.max(96, startHeight + startY - move.clientY)))
    }
    const onUp = () => {
      document.body.style.userSelect = ''
      window.removeEventListener('pointermove', onMove)
      window.removeEventListener('pointerup', onUp)
    }

    document.body.style.userSelect = 'none'
    window.addEventListener('pointermove', onMove)
    window.addEventListener('pointerup', onUp)
  }

  const conversations = useQuery({
    queryKey: ['conversations'],
    queryFn: () => api.listConversations(),
  })
  const providers = useQuery({
    queryKey: ['providers'],
    queryFn: () => api.listProviders({ pageSize: 100 }),
  })

  const messages = useQuery({
    queryKey: ['conversation', activeId],
    queryFn: () => api.listMessages(activeId!),
    enabled: Boolean(activeId),
  })

  const active = useMemo(
    () => conversations.data?.items.find((item) => item.id === activeId) ?? null,
    [conversations.data, activeId],
  )

  // Only what the console would offer in a picker: enabled providers, enabled models.
  const choices = useMemo(() => {
    const rows: ModelChoice[] = []
    for (const provider of providers.data?.items ?? []) {
      if (!provider.enabled) continue
      for (const model of provider.models) {
        if (!model.enabled) continue
        rows.push({ providerId: provider.id, providerName: provider.name, model })
      }
    }
    return rows
  }, [providers.data])

  const current = useMemo(() => {
    if (active) {
      return (
        choices.find(
          (choice) => choice.providerId === active.providerId && choice.model.id === active.modelId,
        ) ?? null
      )
    }
    return draftModel
  }, [active, choices, draftModel])

  const currentContext = active ? active.contextWindow : draftContext
  const currentEffort = active ? active.reasoningEffort : draftEffort

  // The draft starts on the model the last thread used, so a new chat inherits what
  // the reader was already working with instead of asking again.
  useEffect(() => {
    if (activeId || draftModel || choices.length === 0) return
    const last = conversations.data?.items[0]
    const inherited = last
      ? choices.find(
          (choice) => choice.providerId === last.providerId && choice.model.id === last.modelId,
        )
      : undefined
    const pick = inherited ?? choices[0]
    setDraftModel(pick)
    setDraftContext(pick.model.contextWindows.at(-1)?.value ?? 0)
    setDraftEffort(pick.model.reasoningEfforts[0] ?? '')
  }, [activeId, choices, conversations.data, draftModel])

  useEffect(() => {
    const node = scrollRef.current
    if (node) node.scrollTop = node.scrollHeight
  }, [messages.data, streaming])

  // A narrow window must not leave the panel wider than its share allows.
  useEffect(() => {
    const clamp = () => setArtifactsWidth((width) => Math.min(width, widestArtifacts()))
    window.addEventListener('resize', clamp)
    return () => window.removeEventListener('resize', clamp)
  }, [])

  // The header edits the title in place. The row carries the version it was read at,
  // so a stale edit comes back as a conflict instead of overwriting someone else's.
  useEffect(() => {
    setTitleDraft(active?.title ?? '')
  }, [active?.id, active?.title])

  const renameMutation = useMutation({
    mutationFn: (input: { id: string; title: string; version: number }) =>
      api.updateConversation(input.id, { title: input.title, expectedVersion: input.version }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['conversations'] }),
    onError: (err) => {
      setTitleDraft(active?.title ?? '')
      push('error', t('workbench.renameTitle'), errorText(err))
    },
  })

  const commitTitle = () => {
    if (!active) return
    const next = titleDraft.trim()
    if (!next || next === active.title) {
      setTitleDraft(active.title)
      return
    }
    renameMutation.mutate({ id: active.id, title: next, version: active.version })
  }

  const modelMutation = useMutation({
    mutationFn: (input: {
      id: string
      version: number
      providerId: string
      modelId: string
      contextWindow: number
      reasoningEffort: ReasoningEffort
    }) =>
      api.updateConversation(input.id, {
        providerId: input.providerId,
        modelId: input.modelId,
        contextWindow: input.contextWindow,
        reasoningEffort: input.reasoningEffort,
        expectedVersion: input.version,
      }),
    onSuccess: (_data, input) => {
      queryClient.invalidateQueries({ queryKey: ['conversations'] })
      queryClient.invalidateQueries({ queryKey: ['conversation', input.id] })
    },
    onError: (err) => push('error', t('workbench.model'), errorText(err)),
  })

  // Changing the model on a live thread rewrites the conversation; on a blank page it
  // only moves the draft, because there is nothing to write to yet.
  const applyChoice = (choice: ModelChoice, contextWindow: number, effort: ReasoningEffort) => {
    if (active) {
      modelMutation.mutate({
        id: active.id,
        version: active.version,
        providerId: choice.providerId,
        modelId: choice.model.id,
        contextWindow,
        reasoningEffort: effort,
      })
      return
    }
    setDraftModel(choice)
    setDraftContext(contextWindow)
    setDraftEffort(effort)
  }

  const deleteMutation = useMutation({
    mutationFn: (item: Conversation) => api.deleteConversation(item.id, item.version),
    onSuccess: (_data, item) => {
      push('success', t('workbench.deleteTitle'), item.title)
      if (activeId === item.id) setActiveId(null)
      queryClient.invalidateQueries({ queryKey: ['conversations'] })
    },
    onError: (err) => push('error', t('workbench.deleteTitle'), errorText(err)),
  })

  const newChat = () => {
    setActiveId(null)
    setDraft('')
    setStreaming('')
    setDraftModel(current && current.model ? current : choices[0] ?? null)
    setDraftContext(current?.model?.contextWindows.at(-1)?.value ?? 0)
    setDraftEffort(current?.model?.reasoningEfforts[0] ?? '')
    requestAnimationFrame(() => composerRef.current?.focus())
  }

  // The conversation is created by the first message, so an abandoned new chat leaves
  // nothing behind in the list.
  const conversationForSend = async (): Promise<string> => {
    if (activeId) return activeId
    if (!current || !current.model) throw new Error(t('workbench.noModels'))
    const result = await api.createConversation({
      providerId: current.providerId,
      modelId: current.model.id,
      contextWindow: draftContext,
      reasoningEffort: draftEffort,
    })
    setActiveId(result.conversation.id)
    queryClient.invalidateQueries({ queryKey: ['conversations'] })
    return result.conversation.id
  }

  const send = async () => {
    const content = draft.trim()
    if (!content || sending) return
    if (!activeId && !current?.model) {
      push('error', t('workbench.noModels'), t('workbench.noModels'))
      return
    }
    setDraft('')
    setStreaming('')
    setSending(true)
    let conversationId: string | null = null
    const controller = new AbortController()
    abortRef.current = controller
    try {
      conversationId = await conversationForSend()
      await streamReply(
        conversationId,
        content,
          (event) => {
          if (event.event === 'delta') setStreaming((currentText) => currentText + event.text)
          if (event.event === 'error' && event.code !== 'user_cancelled') {
            push('error', t('workbench.thinking'), event.message)
          }
          if (event.event === 'done') {
            setStreaming('')
            queryClient.invalidateQueries({ queryKey: ['conversation', conversationId] })
            queryClient.invalidateQueries({ queryKey: ['conversations'] })
          }
        },
        controller.signal,
      )
    } catch (err) {
      // A stop is not a failure: the server already stored what it had, so the
      // transcript is what the reader should see next.
      if (!controller.signal.aborted) {
        push('error', t('workbench.thinking'), errorText(err))
      }
    } finally {
      abortRef.current = null
      setSending(false)
      setStopping(false)
      setStreaming('')
      // Aborting leaves the local text unverified; an interrupted turn is stored as
      // `partial`, and only a refetch shows what that turned out to be.
      if (conversationId) {
        queryClient.invalidateQueries({ queryKey: ['conversation', conversationId] })
        queryClient.invalidateQueries({ queryKey: ['conversations'] })
      }
    }
  }

  // The stop is a request, not a closed socket: the writer notices it within half a
  // second and ends the stream itself, which is what makes it work across processes.
  // Aborting stays as the fallback for when the request cannot land.
  const stop = async () => {
    if (!activeId || stopping) return
    setStopping(true)
    try {
      await api.cancelConversation(activeId)
    } catch {
      abortRef.current?.abort()
    }
  }

  const items = conversations.data?.items ?? []
  // A call and its answer are rows of the transcript, not sentences: drawn as text they are a
  // paragraph of JSON with no subject. Until they are drawn as their own rows they are not drawn.
  const transcript = (messages.data?.items ?? []).filter((message) => {
    const role = message.role as string
    return role !== 'tool_call' && role !== 'tool_result'
  })
  const composerReady = Boolean(current?.model)

  // The composer, not the textarea, is the resizable box: the text is borderless and
  // grows inside it. The grip sits on the box's top edge because the bottom-right
  // corner belongs to the send control.
  const composer = (
    <>
      <div
        className="wb-composer-handle"
        role="separator"
        aria-orientation="horizontal"
        aria-label={t('workbench.resizeComposer')}
        onPointerDown={resizeComposer}
      />
      <div
        className="wb-composer"
        ref={composerBoxRef}
        style={composerHeight ? { height: composerHeight } : undefined}
      >
        <textarea
          ref={composerRef}
          className="wb-composer-input"
          rows={2}
          value={draft}
          placeholder={t('workbench.placeholder')}
          onChange={(event) => setDraft(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === 'Enter' && !event.shiftKey) {
              event.preventDefault()
              void send()
            }
          }}
        />
        <div className="wb-composer-bar">
          {/* Context for the next turn — files, instructions, skills, knowledge. The
              slot exists so the bar is laid out once, not twice; nothing fills it yet. */}
          <div className="wb-composer-context" />
          <div className="wb-composer-actions">
            {composerReady ? null : <span className="wb-hint">{t('workbench.noModels')}</span>}
            <ModelPicker
              open={pickerOpen}
              onOpenChange={setPickerOpen}
              placement="above"
              choices={choices}
              current={current}
              fallbackLabel={active?.modelId ?? null}
              contextWindow={currentContext}
              effort={currentEffort}
              onPick={applyChoice}
            />
            <button
              type="button"
              className={`wb-send${sending ? ' wb-send-stop' : ''}`}
              aria-label={sending ? t('workbench.stop') : t('workbench.send')}
              title={sending ? t('workbench.stop') : t('workbench.send')}
              disabled={sending ? stopping : !draft.trim() || !composerReady}
              onClick={() => void (sending ? stop() : send())}
            >
              {sending ? <StopIcon size={16} /> : <SendIcon size={16} />}
            </button>
          </div>
        </div>
      </div>
    </>
  )

  return (
    <div
      className={`wb-shell${navCollapsed ? ' wb-shell-collapsed' : ''}${
        artifactsOpen && artifactsExpanded ? ' wb-artifacts-expanded' : ''
      }`}
      ref={shellRef}
    >
      <div className="wb-sidebar" ref={navRef}>
        <div className="wb-rail">
          <button
            type="button"
            className="wb-rail-btn"
            aria-label={navCollapsed ? t('workbench.expandNav') : t('workbench.collapseNav')}
            aria-expanded={!navCollapsed}
            onClick={() => setNavCollapsed((collapsed) => !collapsed)}
          >
            {navCollapsed ? <ChevronRightIcon size={18} /> : <ChevronLeftIcon size={18} />}
          </button>
          <button
            type="button"
            className="wb-rail-btn"
            aria-label={t('workbench.new')}
            disabled={!can('ai:conversations:create')}
            onClick={newChat}
          >
            <PlusIcon size={18} />
          </button>
          <div className="wb-rail-divider" />
          <div className="wb-rail-links">
            <button
              type="button"
              className="wb-rail-btn"
              aria-label={t('nav.workbench')}
              aria-pressed={!navCollapsed}
              onClick={() => setNavCollapsed(false)}
            >
              <WorkbenchIcon size={18} />
            </button>
          </div>
          <div className="wb-rail-bottom">
            {user ? (
              <Menu
                label={t('layout.accountMenu')}
                trigger={<Avatar name={user.name} size={28} plain />}
                header={
                  <>
                    <p className="menu-panel-header-name">{user.name}</p>
                    <p className="menu-panel-header-meta">{user.email || `@${user.username}`}</p>
                  </>
                }
                items={[
                  {
                    label: t('layout.signOut'),
                    icon: <LogOutIcon size={14} />,
                    onSelect: () => void logout(),
                  },
                ]}
              />
            ) : null}
          </div>
        </div>

        <div className="wb-panel">
          <div className="wb-section-head">
            <button
              type="button"
              className="wb-section-title"
              aria-expanded={!navCollapsed}
              onClick={() => setNavCollapsed((collapsed) => !collapsed)}
            >
              <span>{t('nav.workbench')}</span>
              <ChevronDownIcon size={12} />
            </button>
          </div>
          <div className="wb-panel-scroll">
            {conversations.isPending ? (
              <div className="wb-blank">
                <Spinner />
              </div>
            ) : items.length === 0 ? (
              <p className="wb-nav-empty">{t('workbench.emptyDescription')}</p>
            ) : (
              items.map((item) => (
                <div
                  key={item.id}
                  className={`wb-nav-row${item.id === activeId ? ' wb-nav-row-active' : ''}`}
                >
                  <button
                    type="button"
                    className="wb-nav-row-main"
                    onClick={() => {
                      // Seed the title here as well: waiting for the effect below would
                      // paint the header empty for one frame.
                      setTitleDraft(item.title)
                      setActiveId(item.id)
                    }}
                  >
                    <span className="wb-nav-row-title">{item.title}</span>
                    <span className="wb-nav-row-meta">{item.modelId}</span>
                  </button>
                  {can('ai:conversations:delete') ? (
                    <IconButton
                      label={`${t('common.delete')} ${item.title}`}
                      onClick={() => deleteMutation.mutate(item)}
                    >
                      <TrashIcon size={13} />
                    </IconButton>
                  ) : null}
                </div>
              ))
            )}
          </div>
        </div>
      </div>

      <main className="wb-main">
        <header className="wb-header">
          {active ? (
            <input
              className="wb-title"
              value={titleDraft}
              aria-label={t('workbench.renameTitle')}
              spellCheck={false}
              onChange={(event) => setTitleDraft(event.target.value)}
              onBlur={commitTitle}
              onKeyDown={(event) => {
                if (event.key === 'Enter') {
                  event.preventDefault()
                  event.currentTarget.blur()
                } else if (event.key === 'Escape') {
                  setTitleDraft(active.title)
                  event.currentTarget.blur()
                }
              }}
            />
          ) : (
            <span className="wb-header-title">{t('workbench.new')}</span>
          )}
          <div className="wb-header-spacer" />
          {activeId ? (
            <IconButton
              label={
                artifactsOpen ? t('workbench.collapseArtifacts') : t('workbench.expandArtifacts')
              }
              aria-pressed={artifactsOpen}
              onClick={() => {
                setArtifactsOpen(!artifactsOpen)
                if (artifactsOpen) setArtifactsExpanded(false)
              }}
            >
              <PanelRightIcon size={16} />
            </IconButton>
          ) : null}
        </header>

        {activeId ? (
          <>
            <div className="wb-scroll" ref={scrollRef}>
              <div className="wb-thread">
                {messages.isPending ? (
                  <div className="wb-blank">
                    <Spinner />
                  </div>
                ) : transcript.length === 0 && !streaming ? (
                  <p className="wb-hint">{t('workbench.placeholder')}</p>
                ) : (
                  transcript.map((message) => (
                    <article
                      key={message.id}
                      className={`wb-msg ${
                        message.role === 'user' ? 'wb-msg-user' : 'wb-msg-agent'
                      }`}
                    >
                      <div className="wb-turn">
                        {message.role === 'user' ? null : (
                          <span className="wb-turn-meta">
                            {message.modelId}
                            {message.status === 'partial'
                              ? ` · ${t('workbench.stopped')}`
                              : ''}
                          </span>
                        )}
                        <div className="wb-bubble">{message.content}</div>
                      </div>
                    </article>
                  ))
                )}
                {streaming ? (
                  <article className="wb-msg wb-msg-agent">
                    <div className="wb-turn">
                      <span className="wb-turn-meta">{current?.model?.id}</span>
                      <div className="wb-bubble">
                        {streaming}
                        <span className="wb-caret" />
                      </div>
                    </div>
                  </article>
                ) : sending ? (
                  <p className="wb-hint">{t('workbench.thinking')}</p>
                ) : null}
              </div>
            </div>

            <div className="wb-composer-band">{composer}</div>
          </>
        ) : (
          <div className="wb-scroll">
            <div className="wb-landing">
              <h1 className="wb-landing-title">{t('workbench.new')}</h1>
              <div className="wb-composer-band">{composer}</div>
            </div>
          </div>
        )}
      </main>

      {artifactsOpen ? (
        <>
          <div
            className="wb-resize"
            role="separator"
            aria-orientation="vertical"
            aria-label={t('workbench.resizeArtifacts')}
            tabIndex={0}
            onPointerDown={resizeArtifacts}
            onKeyDown={(event) => {
              const step = event.key === 'ArrowLeft' ? 24 : event.key === 'ArrowRight' ? -24 : 0
              if (!step) return
              event.preventDefault()
              setArtifactsWidth((width) =>
                Math.min(widestArtifacts(), Math.max(ARTIFACTS_MIN_WIDTH, width + step)),
              )
            }}
          />
          <aside
            className="wb-artifacts"
            style={artifactsExpanded ? undefined : { width: artifactsWidth }}
          >
            <div className="wb-artifacts-head">
              <span className="wb-artifacts-title">{t('workbench.artifacts')}</span>
              <div className="wb-artifacts-actions">
                <IconButton
                  label={
                    artifactsExpanded
                      ? t('workbench.restoreArtifacts')
                      : t('workbench.maximizeArtifacts')
                  }
                  aria-pressed={artifactsExpanded}
                  onClick={() => setArtifactsExpanded((expanded) => !expanded)}
                >
                  {artifactsExpanded ? <MinimizeIcon size={16} /> : <MaximizeIcon size={16} />}
                </IconButton>
                <IconButton
                  label={t('workbench.collapseArtifacts')}
                  onClick={() => {
                    setArtifactsOpen(false)
                    setArtifactsExpanded(false)
                  }}
                >
                  <PanelRightIcon size={16} />
                </IconButton>
              </div>
            </div>
            <div className="wb-artifacts-body">
              <p className="wb-hint">{t('workbench.artifactsEmpty')}</p>
            </div>
          </aside>
        </>
      ) : null}
    </div>
  )
}

// The model lives in the header as a dropdown, the way LibreChat's ModelSelector does:
// switching models is a change to the open conversation, not a step before starting one.
function ModelPicker({
  open,
  onOpenChange,
  placement = 'below',
  choices,
  current,
  fallbackLabel,
  contextWindow,
  effort,
  onPick,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** `above` when the trigger sits at the bottom of the window, as in the composer. */
  placement?: 'below' | 'above'
  choices: ModelChoice[]
  current: ModelChoice | null
  fallbackLabel: string | null
  contextWindow: number
  effort: ReasoningEffort
  onPick: (choice: ModelChoice, contextWindow: number, effort: ReasoningEffort) => void
}) {
  const { t } = useI18n()
  const model = current?.model ?? null
  const label = model
    ? `${current?.providerName ?? ''} · ${model.displayName || model.id}`
    : (fallbackLabel ?? t('workbench.noModels'))

  // The panel is portalled to <body> and positioned from the trigger: the composer
  // clips its own overflow (that is what keeps the text inside the rounded box), so a
  // panel rendered in place would be cut off at the composer's edge.
  const triggerRef = useRef<HTMLButtonElement>(null)
  const [anchor, setAnchor] = useState<{ top?: number; bottom?: number; right: number } | null>(
    null,
  )

  useEffect(() => {
    if (!open) {
      setAnchor(null)
      return
    }
    const place = () => {
      const trigger = triggerRef.current
      if (!trigger) return
      const rect = trigger.getBoundingClientRect()
      const right = Math.max(8, window.innerWidth - rect.right)
      // Anchored to the button itself: the panel is above the composer in z and is
      // allowed to overlap the text, so clearing the box in y would only push it away.
      if (placement === 'above') {
        setAnchor({ bottom: window.innerHeight - rect.top + 6, right })
      } else {
        setAnchor({ top: rect.bottom + 6, right })
      }
    }
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onOpenChange(false)
    }
    place()
    window.addEventListener('scroll', place, true)
    window.addEventListener('resize', place)
    window.addEventListener('keydown', onKey)
    return () => {
      window.removeEventListener('scroll', place, true)
      window.removeEventListener('resize', place)
      window.removeEventListener('keydown', onKey)
    }
  }, [open, placement, onOpenChange])

  const pickTier = (context: number, nextEffort: ReasoningEffort) => {
    if (!current) return
    onPick(current, context, nextEffort)
  }

  return (
    <div className="wb-picker">
      <button
        ref={triggerRef}
        type="button"
        className="wb-picker-trigger"
        aria-haspopup="dialog"
        aria-expanded={open}
        disabled={choices.length === 0}
        onClick={() => onOpenChange(!open)}
      >
        <span className="wb-picker-label">{label}</span>
        <ChevronDownIcon size={14} />
      </button>

      {open && anchor
        ? createPortal(
            <>
              <div className="wb-popover-scrim" onClick={() => onOpenChange(false)} />
              <div
                className="wb-popover"
                style={{ top: anchor.top, bottom: anchor.bottom, right: anchor.right }}
                role="dialog"
                aria-label={t('workbench.model')}
              >
            <div className="wb-popover-group">
              {choices.map((choice) => {
                const selected =
                  current?.providerId === choice.providerId && current?.model?.id === choice.model.id
                return (
                  <button
                    key={choiceKey(choice.providerId, choice.model.id)}
                    type="button"
                    className={`wb-popover-row${selected ? ' wb-popover-row-active' : ''}`}
                    onClick={() => {
                      onPick(
                        choice,
                        choice.model.contextWindows.at(-1)?.value ?? 0,
                        choice.model.reasoningEfforts[0] ?? '',
                      )
                      onOpenChange(false)
                    }}
                  >
                    <span className="wb-popover-row-text">
                      <span className="wb-popover-row-title">
                        {choice.model.displayName || choice.model.id}
                      </span>
                      <span className="wb-popover-row-meta">{choice.providerName}</span>
                    </span>
                    {selected ? <CheckIcon size={14} /> : null}
                  </button>
                )
              })}
            </div>

            {model && (model.contextWindows.length > 0 || model.reasoningEfforts.length > 0) ? (
              <div className="wb-popover-fields">
                {model.contextWindows.length > 0 ? (
                  <label className="wb-popover-field">
                    <span>{t('workbench.context')}</span>
                    <select
                      value={String(contextWindow)}
                      onChange={(event) => pickTier(Number(event.target.value), effort)}
                    >
                      {model.contextWindows.map((option) => (
                        <option key={option.value} value={option.value}>
                          {option.label || option.value}
                        </option>
                      ))}
                    </select>
                  </label>
                ) : null}
                {model.reasoningEfforts.length > 0 ? (
                  <label className="wb-popover-field">
                    <span>{t('workbench.effort')}</span>
                    <select
                      value={effort}
                      onChange={(event) =>
                        pickTier(contextWindow, event.target.value as ReasoningEffort)
                      }
                    >
                      {model.reasoningEfforts.map((option) => (
                        <option key={option} value={option}>
                          {option}
                        </option>
                      ))}
                    </select>
                  </label>
                ) : null}
              </div>
            ) : null}
              </div>
            </>,
            document.body,
          )
        : null}
    </div>
  )
}
