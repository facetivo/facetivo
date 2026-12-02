import './chat-content.css'
import { newID } from '@console/lib/id'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Navigate, useLocation, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { AssistantRuntimeProvider, SelectionToolbarPrimitive, SuggestionPrimitive, ThreadPrimitive, useExternalStoreRuntime } from '@assistant-ui/react'
import { Button, IconButton, Modal, Spinner } from '@console/components/ui'
import { ChevronDownIcon, PanelRightIcon, RobotIcon, ShareIcon, TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import type { Agent, ChatMessage } from '@console/types'
import { press } from '@console/lib/analytics'
import { localizedList } from '@console/lib/text'
import { ApiError, workbenchApi as api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { ShareBar } from './sharing/ShareBar'
import { ShareDialog } from './sharing/ShareDialog'
import { useToast } from '@console/state/toast'
import type { Conversation, PendingQuestion, ReasoningEffort } from '@console/types'
import { isPresetCommand, usePresets } from '../../components/presets/usePresets'
import { shrinkPicture } from '@console/lib/images'
import { inlineTags, PICTURE_TAG } from '@console/lib/inlineTags'
import ScratchpadDialog from './composer/ScratchpadDialog'
import ArtifactsPanel from '../../components/artifacts/ArtifactsPanel'
import ArtifactBody from '../../components/artifacts/ArtifactBody'
import PagePicker from '../../components/artifacts/PagePicker'
import { useShell } from '../shell/Shell'
import { WorkPane, PanelBar, usePaneOpen } from '../shell/Pane'
import { useSpace } from '../../state/space'
import { ConversationThread } from './thread/ConversationThread'
import { QuestionPanel, questionDraftKey, type ModelChoice } from './composer/ChatControls'
import ChatComposer, { type StagedPreset } from './composer/ChatComposer'
import { useArtifactWorkspace } from './artifacts/useArtifactWorkspace'
import { ConversationChartScope } from '../../chart-spec/render/ConversationChartScope'
import { convertProjectedMessage, projectConversation, submissionText } from './state/conversationProjection'
import type { RichComposerHandle } from './composer/RichComposer'
import {
  conversationSpaceKey, getConversationStore, answerBlock, interactionMatchesQuestion, isVersionedQuestion, makeOptimistic, turnIsActive, useConversationStore,
  type ConversationState, type ConversationStore, type PendingSubmission,
} from './state/conversationStore'

// A fenced block that says it is SQL, counted rather than interpreted: the point is to tell somebody
// "this answer contains queries" before they hand it to a reader, not to rewrite their answer.
const SQL_FENCE = /^```\s*(sql|mysql|postgres|postgresql|clickhouse|hive|spark|trino|starrocks)\b/gim

function sqlBlockCount(content: string): number {
  return content.match(SQL_FENCE)?.length ?? 0
}

export function ChatPage() {
  const { conversationId } = useParams()
  const space = useSpace()
  const { user } = useAuth()
  const scope = `${user!.id}:${space.key}`
  const { store, state } = useConversationStore(scope, conversationId ?? null)
  const targetSpace = state.snapshot ? conversationSpaceKey(state.snapshot.conversation.groupId) : space.key
  if (targetSpace !== space.key) {
    return <Navigate to={`/s/${encodeURIComponent(targetSpace)}/c/${encodeURIComponent(conversationId!)}`} replace />
  }
  return <ConversationPage key={`${scope}:${conversationId ?? 'new'}`} scope={scope} activeId={conversationId ?? null} store={store} state={state} />
}


function ConversationPage({ scope, activeId, store, state }: {
  scope: string; activeId: string | null; store: ConversationStore; state: ConversationState
}) {
  const { t, errorText, locale, relative } = useI18n()
  const { push } = useToast()
  const space = useSpace()
  const navigate = useNavigate()
  const { pathname } = useLocation()
  const historyRoute = pathname === space.href('/history')
  const queryClient = useQueryClient()
  const { shellWidth, railWidth, artifactsExpanded, setArtifactsExpanded } = useShell()
  useEffect(() => () => setArtifactsExpanded(false), [setArtifactsExpanded])
  const snapshot = state.snapshot
  const active = snapshot?.conversation ?? null
  const turn = snapshot?.turn
  const pending = snapshot?.pending ?? null
  const [questionReveal, setQuestionReveal] = useState(0)
  const inFlight = turnIsActive(turn)
  const running = turn?.status === 'queued' || turn?.status === 'running'
  const [historyOpen, setHistoryOpen] = usePaneOpen('chat', false)
  const [search, setSearch] = useSearchParams()
  const artifactRoute = search.get('artifact')
  const [narrow, setNarrow] = useState(() => window.innerWidth < 768)
  const draftKey = `facetivo.chat.draft:${scope}:${activeId ?? 'new'}`
  const [draft, setDraftState] = useState(() => readStorage(sessionStorage, draftKey).replace(/\[\[img:upload:[^\]]+\]\]/g, ''))
  const draftRef = useRef(draft)
  const setDraft = useCallback((value: string) => {
    draftRef.current = value
    setDraftState(value)
    writeStorage(sessionStorage, draftKey, value.replace(/\[\[img:upload:[^\]]+\]\]/g, ''))
  }, [draftKey])
  const mounted = useRef(true)
  useEffect(() => {
    mounted.current = true
    return () => { mounted.current = false }
  }, [])
  const notifyError = (error: unknown) => push('error', t('workbench.turnFailed'), errorText(error))
  const homeKey = space.personal ? '' : space.key
  const conversations = useInfiniteQuery({
    queryKey: ['conversations', homeKey, scope],
    queryFn: ({ pageParam }) => api.listConversations({ cursor: pageParam || undefined, group: homeKey }),
    initialPageParam: '', getNextPageParam: (page) => page.nextCursor || undefined,
  })
  const threads = useMemo(() => conversations.data?.pages.flatMap((page) => page.items) ?? [], [conversations.data])
  const providers = useQuery({ queryKey: ['providers'], queryFn: () => api.listProviders({ pageSize: 100 }) })
  // The agents this space offers as a way to start a thread. Read once per space, not per keystroke.
  const agentChoices = useQuery({
    queryKey: ['agents', 'chat', homeKey, scope],
    queryFn: () => api.listAgents({ home: homeKey, pageSize: 50 }),
  })
  const choices = useMemo<ModelChoice[]>(() => (providers.data?.items ?? []).filter((provider) => provider.enabled)
    .flatMap((provider) =>
      provider.models
        .filter((model) => model.enabled && model.purpose !== 'utility')
        .map((model) => ({ providerId: provider.id, providerName: provider.name, model })),
    ), [providers.data])
  const [draftModel, setDraftModel] = useState<ModelChoice | null>(null)
  // Which agent a new thread starts from. Kept here rather than in the composer: it decides how the
  // conversation is created, and the composer only shows the choice.
  const [pickedAgent, setPickedAgent] = useState<Agent | null>(null)
  const [selecting, setSelecting] = useState(false)
  const [shareOpen, setShareOpen] = useState(false)
  // What a share can carry: a summary, a reasoning trace or a tool row is part of an answer, not a
  // message somebody would publish on its own.
  // What a share publishes is a question or an answer — each half of a turn on its own, because
  // sometimes the answer is the thing worth sending and sometimes the question is.
  const unitsOf = (items: ChatMessage[]) => {
    const seen = new Set<string>()
    for (const one of items) {
      if (!one.turnId || one.role === 'reasoning') continue
      if (one.role === 'user') seen.add(`q:${one.turnId}`)
      else if (one.role === 'assistant' || one.role === 'tool_result') seen.add(`a:${one.turnId}`)
    }
    return [...seen]
  }
  const selectableUnits = useMemo(() => unitsOf(snapshot?.items ?? []), [snapshot?.items])
  const [picked, setPicked] = useState<Set<string>>(() => new Set())
  const [draftContext, setDraftContext] = useState(0)
  const [draftEffort, setDraftEffort] = useState<ReasoningEffort>('')
  const current = active ? choices.find((choice) => choice.providerId === active.providerId && choice.model.id === active.modelId) ?? null : draftModel
  useEffect(() => {
    if (activeId || draftModel || !choices.length) return
    const previous = threads[0]
    const choice = choices.find((one) => one.providerId === previous?.providerId && one.model.id === previous?.modelId) ?? choices[0]
    setDraftModel(choice)
    setDraftContext(choice.model.contextWindows.at(-1)?.value ?? 0)
    setDraftEffort(choice.model.reasoningEfforts[0] ?? '')
  }, [activeId, choices, draftModel, threads])

  const conversationId = active?.id
  useEffect(() => {
    if (!conversationId) return
    void queryClient.invalidateQueries({ queryKey: ['conversations', homeKey] })
  }, [conversationId, active?.title, active?.version, homeKey, queryClient])

  const [titleDraft, setTitleDraft] = useState('')
  const cancelledTitle = useRef(false)
  const [deleteTarget, setDeleteTarget] = useState<Conversation | null>(null)
  const deleteRequest = useRef(false)
  useEffect(() => setTitleDraft(active?.title ?? ''), [active?.id, active?.title])
  const rename = useMutation({
    mutationFn: (input: { conversation: Conversation; title: string }) => api.updateConversation(input.conversation.id, {
      title: input.title, expectedVersion: input.conversation.version,
    }),
    onSuccess: () => { store.reconnect(); void queryClient.invalidateQueries({ queryKey: ['conversations'] }) },
    onError: (error) => { setTitleDraft(active?.title ?? ''); notifyError(error) },
  })
  const commitTitle = () => {
    if (cancelledTitle.current) { cancelledTitle.current = false; return }
    if (!active || rename.isPending) return
    const title = titleDraft.trim()
    if (!title || title === active.title) { setTitleDraft(active.title); return }
    rename.mutate({ conversation: active, title })
  }
  const remove = useMutation({
    mutationFn: (conversation: Conversation) => api.deleteConversation(conversation.id, conversation.version),
    onSuccess: (_result, conversation) => {
      setDeleteTarget(null)
      if (activeId === conversation.id) navigate(space.href(''))
      void queryClient.invalidateQueries({ queryKey: ['conversations'] })
    }, onError: notifyError,
  })
  const confirmDelete = () => {
    if (!deleteTarget || deleteRequest.current) return
    deleteRequest.current = true
    remove.mutate(deleteTarget, { onSettled: () => { deleteRequest.current = false } })
  }
  const applyChoice = async (choice: ModelChoice, contextWindow: number, reasoningEffort: ReasoningEffort) => {
    if (inFlight || state.submission || !store.acquire()) return
    try {
      if (active) {
        await api.updateConversation(active.id, {
          providerId: choice.providerId, modelId: choice.model.id, contextWindow, reasoningEffort, expectedVersion: active.version,
        })
        store.reconnect()
      } else { setDraftModel(choice); setDraftContext(contextWindow); setDraftEffort(reasoningEffort) }
    } catch (error) { notifyError(error) } finally { store.release() }
  }

  const presets = usePresets(activeId, homeKey, scope)
  const [staged, setStaged] = useState<StagedPreset[]>([])
  const stageCommand = async (line: string) => {
    const answer = await presets.run(line)
    if (!answer) return false
    if (!mounted.current) return true
    if (answer.ok) {
      setStaged((previous) => [...previous.filter((one) => one.key !== answer.key), {
        action: answer.action, key: answer.key, title: answer.title,
      }])
      push('success', t('workbench.presetDeferred'), answer.title)
    } else push('error', t('workbench.presetUnknown'), answer.key)
    if (mounted.current && draftRef.current.trim() === line.trim()) setDraft('')
    return true
  }
  const pickCommand = async (line: string) => {
    if (inFlight || state.submission || !store.acquire()) return
    try { await stageCommand(line) } catch (error) { if (mounted.current) notifyError(error) } finally { store.release() }
  }
  const dropPreset = async (key: string) => {
    if (inFlight || state.submission || !store.acquire()) return
    try { await presets.apply('drop', key) } catch (error) { notifyError(error) } finally { store.release() }
  }

  const postSubmission = async (submission: PendingSubmission) => {
    const id = submission.conversationId!
    const target = getConversationStore(scope, id)
    target.dispatch({ type: 'requestError', error: null })
    target.dispatch({ type: 'submission', submission })
    if (target.getState().optimistic?.id !== submission.clientMessageId) {
      target.dispatch({ type: 'optimistic', message: makeOptimistic(id, submission.clientMessageId, submission.content) })
    }
    try {
      const result = await api.submitConversationTurn(id, {
        clientMessageId: submission.clientMessageId, content: submission.content,
      })
      target.dispatch({ type: 'ack', ...result })
      // The turn exists now, so this is the moment to read it: the stream that was open before the
      // send ended on the server's own "nothing to follow" frame. Follow it without announcing a
      // reconnect — the request that created the turn just succeeded.
      target.follow()
      if (!activeId && mounted.current) writeStorage(sessionStorage, `facetivo.chat.draft:${scope}:${id}`, draftRef.current)
    } catch (error) {
      if (error instanceof ApiError && error.status < 500 && target.getState().submission?.clientMessageId === submission.clientMessageId) {
        target.dispatch({ type: 'submission', submission: null })
        target.dispatch({ type: 'optimistic', message: null })
        const key = `facetivo.chat.draft:${scope}:${id}`
        if (mounted.current && !draftRef.current) setDraft(submission.content)
        if (!readStorage(sessionStorage, key)) writeStorage(sessionStorage, key, mounted.current ? draftRef.current || submission.content : submission.content)
        target.dispatch({ type: 'requestError', error })
      }
      notifyError(error)
      target.reconnect()
    } finally {
      if (!activeId) {
        if (store.getState().submission?.clientMessageId === submission.clientMessageId) store.dispatch({ type: 'submission', submission: null })
        if (store.getState().optimistic?.id === submission.clientMessageId) store.dispatch({ type: 'optimistic', message: null })
        if (mounted.current) navigate(space.href(`/c/${id}`))
      }
      void queryClient.invalidateQueries({ queryKey: ['conversations'] })
    }
  }

  // A pasted picture becomes `[[img:<id>]]` where the cursor was: text, like everything else in the
  // message, which is why it can be moved, copied and deleted.
  const uploads = useRef(new Set<string>())
  const [uploading, setUploading] = useState(false)
  const executionTarget = active ?? pickedAgent
  const executionModel = executionTarget
    ? providers.data?.items.find((one) => one.id === executionTarget.providerId)?.models.find((one) => one.id === executionTarget.modelId)
    : current?.model
  useEffect(() => () => {
    // Temporary references must not restore as uploaded attachments, and async results must not write into another conversation.
    writeStorage(sessionStorage, draftKey, draftRef.current.replace(/\[\[img:upload:[^\]]+\]\]/g, ''))
  }, [draftKey])
  const addImages = async (files: File[]) => {
    if (!executionModel?.vision) {
      push('error', t('workbench.picturesNeedVision'))
      return
    }
    const stagedFiles = files.filter((file) => file.type.startsWith('image/')).map((file) => {
      const id = `upload:${newID()}`
      uploads.current.add(id)
      richRef.current?.insertPicture(id, '')
      return { id, file }
    })
    if (!stagedFiles.length) return
    setUploading(true)
    await Promise.all(stagedFiles.map(async ({ id, file }) => {
      let reference = ''
      try {
        const picture = await shrinkPicture(file)
        if (!mounted.current) return
        const { object } = await api.uploadObject(picture, { prefix: 'chat/' })
        reference = `[[img:${object.id}]]`
      } catch (error) { if (mounted.current) notifyError(error) }
      finally {
        uploads.current.delete(id)
        if (mounted.current) {
          setDraft(draftRef.current.replaceAll(`[[img:${id}]]`, reference))
          setUploading(uploads.current.size > 0)
        }
      }
    }))
  }

  const send = async (content: string) => {
    const text = content.trim()
    if (uploads.current.size || /\[\[img:upload:/.test(text)) {
      if (!draftRef.current) setDraft(content)
      return
    }
    // An agent brings its own model, so a thread started from one needs no model picked by hand.
    if (!text || inFlight || state.submission || (activeId && (!snapshot || state.connection !== 'connected'))) return
    if (inlineTags(text).some((one) => one.tag === PICTURE_TAG) && !executionModel?.vision) {
      if (!draftRef.current) setDraft(text)
      push('error', t('workbench.picturesNeedVision'))
      return
    }
    if (!store.acquire()) return
    let id = activeId
    press('chat.send')
    setDraft('')
    try {
      if (isPresetCommand(text) && await stageCommand(text)) return
      if (!activeId && !current && !pickedAgent) throw new Error(t('workbench.noModels'))
      const clientMessageId = newID()
      store.dispatch({ type: 'optimistic', message: makeOptimistic(id ?? '', clientMessageId, text) })
      if (!id) {
        const result = await api.createConversation(pickedAgent
          ? { groupId: homeKey, agentId: pickedAgent.id, providerId: pickedAgent.providerId,
              modelId: pickedAgent.modelId, contextWindow: pickedAgent.contextWindow,
              reasoningEffort: pickedAgent.reasoningEffort }
          : { groupId: homeKey, providerId: current!.providerId, modelId: current!.model.id,
              contextWindow: draftContext, reasoningEffort: draftEffort })
        if (mounted.current) setPickedAgent(null)
        id = result.conversation.id
        const snapshot = await api.conversationSnapshot(id)
        getConversationStore(scope, id).dispatch({ type: 'snapshot', snapshot })
      }
      for (const preset of staged) {
        if (preset.action === 'drop') await api.dropPreset(id, preset.key)
        else await api.installPreset(id, preset.key)
      }
      if (mounted.current) setStaged([])
      void queryClient.invalidateQueries({ queryKey: ['presets', 'installed', id] })
      const submission = { clientMessageId, content: text, conversationId: id }
      store.dispatch({ type: 'submission', submission })
      await postSubmission(submission)
    } catch (error) {
      store.dispatch({ type: 'optimistic', message: null })
      if (mounted.current) {
        if (!draftRef.current) setDraft(text)
        if (!activeId && id) {
          writeStorage(sessionStorage, `facetivo.chat.draft:${scope}:${id}`, draftRef.current)
          navigate(space.href(`/c/${id}`))
        }
      }
      notifyError(error)
    } finally { store.release() }
  }
  const retrySubmission = async () => {
    const submission = store.getState().submission
    if (!submission || !submission.conversationId || !store.acquire()) return
    try { await postSubmission(submission) } finally { store.release() }
  }

  const previousQuestion = useRef<PendingQuestion | null>(null)
  useEffect(() => {
    store.dispatch({ type: 'requestError', error: null })
  }, [store, pending?.id, pending?.version])
  useEffect(() => {
    const previous = previousQuestion.current
    if (previous && (pending?.id !== previous.id || pending.version !== previous.version)) {
      const tool = snapshot?.tools.find((tool) => tool.id === previous.id)
      if (tool && tool.status !== 'awaiting_input') {
        try { sessionStorage.removeItem(questionDraftKey(scope, previous)) } catch {}
      }
    }
    previousQuestion.current = pending
  }, [pending, snapshot?.tools, scope])
  const respond = async (question: PendingQuestion, action: 'answer' | 'skip', content?: string) => {
    const latestState = store.getState()
    const latest = latestState.snapshot?.pending ?? null
    if (!latest || !isVersionedQuestion(latest) || latest.id !== question.id || latest.version !== question.version) return
    if (answerBlock({ question: latest, turn: latestState.snapshot?.turn ?? null,
      connection: latestState.connection, stopping })) return
    const previous = latestState.interaction
    if (previous && !interactionMatchesQuestion(previous, question)) return
    if (!store.acquire()) return
    const request = previous ?? {
      callId: latest.id, turnId: latest.turnId, version: latest.version, action, content, requestId: newID(),
    }
    store.dispatch({ type: 'interaction', interaction: request })
    store.dispatch({ type: 'requestError', error: null })
    try {
      const result = await api.respondInteraction(request.callId, {
        requestId: request.requestId, expectedVersion: request.version, action: request.action, content: request.content,
      })
      store.dispatch({ type: 'ack', turn: result.turn })
      // The answer starts the run again, and the stream that was open before it ended on the
      // server's "nothing to follow" frame — the turn was waiting, which is a turn that writes
      // nothing. Follow it now, without announcing a reconnect: this request just succeeded.
      store.follow()
      if (store.getState().interaction?.requestId === request.requestId) store.dispatch({ type: 'interaction', interaction: null })
      try { sessionStorage.removeItem(questionDraftKey(scope, question)) } catch {}
    } catch (error) {
      const currentQuestion = store.getState().snapshot?.pending
      if (!currentQuestion || !interactionMatchesQuestion(request, currentQuestion)) return
      if (error instanceof ApiError && error.status < 500) {
        if (store.getState().interaction?.requestId === request.requestId) store.dispatch({ type: 'interaction', interaction: null })
        store.dispatch({ type: 'requestError', error })
        store.reconnect()
      }
      notifyError(error)
    } finally { store.release() }
  }
  const [stopping, setStopping] = useState(false)
  const stop = async () => {
    const latest = store.getState().snapshot?.turn
    if (!latest || !turnIsActive(latest) || stopping) return
    press('chat.stop')
    setStopping(true)
    try {
      const result = await api.cancelTurn(latest.id)
      store.dispatch({ type: 'ack', turn: result.turn })
    } catch (error) { notifyError(error) } finally { setStopping(false) }
  }
  const feedbackRequests = useRef(new Set<string>())
  const rate = async (messageId: string, feedback: number) => {
    const source = store.getState().snapshot?.items.find((row) => row.id === messageId)
    if (!source || source.role !== 'assistant' || feedbackRequests.current.has(messageId)) return
    feedbackRequests.current.add(messageId)
    store.dispatch({ type: 'feedback', id: source.id, feedback })
    try { await api.rateMessage(source.id, feedback) }
    catch (error) {
      const latest = store.getState().snapshot?.items.find((row) => row.id === source.id)
      if (latest?.version === source.version && latest.feedback === feedback) store.dispatch({ type: 'feedback', id: source.id, feedback: source.feedback })
      notifyError(error)
    } finally { feedbackRequests.current.delete(messageId) }
  }

  const { optimistic, userMessageKeys } = state
  const projected = useMemo(() => projectConversation({ snapshot, optimistic, userMessageKeys }), [snapshot, optimistic, userMessageKeys])
  const sending = state.busy && Boolean(optimistic)
  const showThread = Boolean(activeId || projected.length)
  const starters = localizedList(active?.starters ?? pickedAgent?.starters,
    active?.agentDefaultLocale ?? pickedAgent?.defaultLocale ?? 'en', locale)
  const suggestions = projected.length ? [] : starters.map((prompt) => ({ prompt }))
  const runtime = useExternalStoreRuntime({
    messages: projected, convertMessage: convertProjectedMessage,
    isRunning: Boolean(running), isLoading: Boolean(activeId && !snapshot),
    isSendDisabled: uploading || state.busy || Boolean(state.submission) || inFlight || Boolean(activeId && (!snapshot || state.connection !== 'connected')),
    activeRunId: turn?.id,
    suggestions,
    onNew: async (message) => { await send(submissionText(message)) },
    onCancel: stop,
  })
  useEffect(() => { runtime.thread.composer.setText(draft) }, [runtime, draft])
  useEffect(() => runtime.thread.composer.subscribe(() => {
    const text = runtime.thread.composer.getState().text
    if (text !== draftRef.current) setDraft(text)
  }), [runtime, setDraft])
  const composerRef = useRef<HTMLDivElement>(null)
  const richRef = useRef<RichComposerHandle>(null)
  const [scratchOpen, setScratchOpen] = useState(false)
  const [scratchScope, setScratchScope] = useState<'memory' | 'note'>('memory')
  const prefix = draft.startsWith('/') && !draft.includes(' ') ? draft.slice(1) : null
  const commandItems = prefix === null ? [] : presets.available.filter((preset) => preset.key.startsWith(prefix))
  const composer = <ChatComposer
    landing={!showThread}
    onDraft={setDraft} inputRef={composerRef} richRef={richRef} draft={draft} pending={pending} busy={state.busy} uploading={uploading}
    inFlight={inFlight} running={Boolean(running)} stopping={stopping}
    cancelRequested={Boolean(turn?.cancelRequestedAt)}
    commands={commandItems} availablePresets={presets.available} onCommand={(line) => void pickCommand(line)}
    installed={presets.installed} onDropPreset={(key) => void dropPreset(key)}
    staged={staged} onUnstage={(preset) => setStaged((previous) => previous.filter((one) => one !== preset))}
    onOpenMemory={(scope) => { setScratchScope(scope); setScratchOpen(true) }}
    onAddImages={(files) => void addImages(files)}
    agents={activeId ? undefined : agentChoices.data?.items} agent={pickedAgent}
    onPickAgent={(next) => setPickedAgent(next)}
    context={snapshot?.context} choices={choices} current={current} fallbackLabel={active?.modelId}
    modelsLoading={providers.isPending}
    contextWindow={active?.contextWindow ?? draftContext} effort={active?.reasoningEffort ?? draftEffort}
    pickerDisabled={state.busy || inFlight || Boolean(state.submission) || Boolean(activeId && !snapshot)}
    onPickModel={(choice, context, effort) => void applyChoice(choice, context, effort)}
    onSubmit={() => void runtime.thread.composer.send()} hasConversation={Boolean(activeId)} />

  const artifacts = useArtifactWorkspace({ scope, homeKey, route: artifactRoute, setNarrow,
    setSearch, shellWidth, railWidth,
    historyWidth: historyOpen || historyRoute ? 20 * parseFloat(getComputedStyle(document.documentElement).fontSize) : 0,
    collapse: () => setArtifactsExpanded(false) })
  const { documents, pages, openTab, strip, openArtifact, newTab, closeTab } = artifacts
  useEffect(() => {
    if (narrow || !artifacts.open) setArtifactsExpanded(false)
  }, [narrow, artifacts.open, setArtifactsExpanded])

  const openPageReference = async (reference: string) => {
    try {
      if (/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(reference)) {
        const { document } = await api.getDocument(reference)
        if (!mounted.current) return
        if ((document.groupId ?? '') === homeKey) openArtifact(document.id)
        else push('error', t('workbench.artifactNotFound'))
        return
      }
      // Resolve names only within the current home and traverse pages to find documents later in the catalog.
      const fresh = await api.listDocuments({ group: homeKey, pageSize: 100 })
      const items = [...fresh.items]
      for (let index = 2; items.length < fresh.total; index++) {
        const next = await api.listDocuments({ group: homeKey, pageSize: 100, page: index })
        if (!mounted.current) return
        if (!next.items.length) break
        items.push(...next.items)
      }
      if (!mounted.current) return
      const page = items.find((one) => one.id === reference) ?? items.find((one) => one.slug === reference)
      if (page) openArtifact(page.id)
      else push('error', t('workbench.artifactNotFound'))
    } catch (error) { if (mounted.current) notifyError(error) }
  }
  const emptyTurn = inFlight && !snapshot?.items.some((message) => message.turnId === turn?.id && message.role !== 'user' && (message.content || message.reasoning)) && !snapshot?.tools.some((tool) => tool.turnId === turn?.id)
  const artifactOnly = narrow && artifactRoute !== null
  const connectionLabel = state.connection === 'reconnecting' ? t('workbench.reconnecting')
    : state.connection === 'disconnected' ? t('workbench.disconnected') : ''

  const questionBlock = answerBlock({ question: pending, turn, connection: state.connection, busy: state.busy, stopping })
  const questionPhase = state.interaction ? state.busy ? 'submitting' : 'unconfirmed'
    : state.requestError ? 'rejected' : 'ready'
  const retryable = pending && state.interaction && interactionMatchesQuestion(state.interaction, pending)
    ? state.interaction : null
  return <AssistantRuntimeProvider runtime={runtime}>
    <WorkPane label={t('workbench.history')} listHref={space.href('/history')} className="wb-chat-pane"
      auxiliary={artifacts.open && !narrow ? <>
      <div className="wb-resize" role="separator" aria-orientation="vertical" aria-label={t('workbench.resizeArtifacts')} tabIndex={0}
        onPointerDown={artifacts.resize} onKeyDown={(event) => {
          const step = event.key === 'ArrowLeft' ? 24 : event.key === 'ArrowRight' ? -24 : 0
          if (step) { event.preventDefault(); artifacts.resizeKey(step) }
        }} />
      <ArtifactsPanel width={artifacts.width} expanded={artifactsExpanded} tabs={strip} activeId={openTab?.id ?? null}
        onActivate={artifacts.setActiveTab} onCloseTab={closeTab} onNewTab={newTab} onToggleExpanded={() => {
          if (!artifactsExpanded) press('chat.artifact.open')
          setArtifactsExpanded(!artifactsExpanded)
        }} onClose={artifacts.close}
        onOpenFull={openTab?.docId ? () => navigate(space.href(`/doc/${encodeURIComponent(openTab.docId!)}`)) : undefined}>
        {openTab?.docId ? <ArtifactBody documentId={openTab.docId} scope={scope} homeKey={homeKey} />
          : <PagePicker pages={pages} loading={documents.isPending} error={documents.error}
            onRetry={() => void documents.refetch()} onPick={openArtifact} />}
      </ArtifactsPanel>
    </> : null}
      expanded={artifactsExpanded && !narrow}
      detailSelected={!historyRoute} open={historyRoute || historyOpen && !artifacts.hideHistory} onOpenChange={(open) => {
        if (open && artifacts.hideHistory) artifacts.close()
        setHistoryOpen(open)
        if (historyRoute && !open) navigate(space.href())
      }}
      head={historyRoute ? <h1 className="wb-page-title">{t('workbench.history')}</h1> : <header className="wb-header wb-chat-header">
        {active ? <input className="wb-title" value={titleDraft} aria-label={t('workbench.renameTitle')} spellCheck={false}
          onFocus={() => { cancelledTitle.current = false }}
          onChange={(event) => setTitleDraft(event.target.value)} onBlur={commitTitle} onKeyDown={(event) => {
            if (event.nativeEvent.isComposing) return
            if (event.key === 'Enter') event.currentTarget.blur()
            if (event.key === 'Escape') { cancelledTitle.current = true; setTitleDraft(active.title); event.currentTarget.blur() }
          }} /> : null}
        <div className="wb-header-spacer" />
        {activeId ? <IconButton label={t('shared.title')} onClick={() => setShareOpen(true)}><ShareIcon size={16} /></IconButton> : null}
        {active?.agentName ? <span className="wb-agent-chip"><RobotIcon size={12} />{active.agentName}</span> : null}
        {activeId ? <IconButton
          label={artifactOnly || artifacts.open ? t('workbench.collapseArtifacts') : t('workbench.expandArtifacts')}
          aria-pressed={artifactOnly || artifacts.open}
          onClick={() => {
            // One control, both ways. On a phone this used to only ever open, so leaving the
            // document needed a second button somewhere else; a button that cannot be pressed
            // again is half a button.
            if (narrow) {
              if (artifactOnly) artifacts.close()
              else if (openTab?.docId) openArtifact(openTab.docId)
              else setSearch((previous) => { const next = new URLSearchParams(previous); next.set('artifact', ''); return next })
              return
            }
            artifacts.setOpen(!artifacts.open)
            if (artifacts.open) setArtifactsExpanded(false)
          }}
        ><PanelRightIcon size={16} /></IconButton> : null}
      </header>}
      panel={<><PanelBar label={t('workbench.history')} count={threads.length} />
        <div className="wb-pane-scroll" onScroll={(event) => {
          const node = event.currentTarget
          if (node.scrollHeight - node.scrollTop - node.clientHeight < 240 && conversations.hasNextPage && !conversations.isFetching && !conversations.isError) void conversations.fetchNextPage()
        }}>
          {conversations.isPending ? <div className="wb-blank"><Spinner /></div>
            : conversations.isError && !conversations.data ? <div role="alert">{errorText(conversations.error)}<button type="button" onClick={() => void conversations.refetch()}>{t('workbench.loadRetry')}</button></div>
            : threads.length ? threads.map((item) => <div key={item.id} className={`wb-row wb-chat-history-row${item.id === activeId ? ' wb-row-on' : ''}`}>
              <button type="button" className="wb-row-main" aria-current={item.id === activeId ? 'page' : undefined}
                title={item.title} onClick={() => navigate(space.href(`/c/${item.id}`))}>
                <span className="wb-row-name">{item.title}</span>
              </button>
              <time className="wb-row-aside" dateTime={item.updatedAt}>{relative(item.updatedAt)}</time>
              <button type="button" className="wb-row-action" aria-label={`${t('common.delete')} ${item.title}`} disabled={remove.isPending} onClick={() => { remove.reset(); setDeleteTarget(item) }}><TrashIcon size={13} /></button>
            </div>) : <p className="wb-pane-empty">{t('workbench.emptyDescription')}</p>}
          {conversations.isError && conversations.data ? <div role="alert">{errorText(conversations.error)}
            {!conversations.isFetchNextPageError ? <button type="button" disabled={conversations.isFetching}
              onClick={() => void conversations.refetch()}>{t('workbench.loadRetry')}</button> : null}
          </div> : null}
          {conversations.isFetchNextPageError || conversations.hasNextPage ? <button type="button"
            disabled={conversations.isFetching} onClick={() => void conversations.fetchNextPage()}>
            {t(conversations.isFetchNextPageError ? 'workbench.loadRetry' : 'workbench.loadMore')}
          </button> : null}
          {conversations.isFetchingNextPage ? <Spinner /> : null}
        </div>
      </>}>
      <ThreadPrimitive.Root className="wb-conversation wb-content-chat wb-aui-thread aui-thread" data-new={!activeId || undefined} data-stream-paused={state.connection !== 'connected' || undefined} style={artifactOnly ? { display: 'none' } : undefined}>
        {connectionLabel ? <div className="wb-connection-state aui-connection" data-state={state.connection} role="status">
          {connectionLabel}{state.error ? <span>{errorText(state.error)}</span> : null}
          <button type="button" onClick={store.reconnect}>{t('workbench.reconnect')}</button>
        </div> : null}
        {state.requestError && !pending ? <div className="wb-turn-error" role="alert">{errorText(state.requestError)}
          <button type="button" onClick={() => store.dispatch({ type: 'requestError', error: null })}>{t('common.close')}</button>
        </div> : null}
        {state.submission && !state.busy ? <div className="wb-turn-error aui-submit-retry" role="alert">{t('workbench.submissionUnconfirmed')}
          <button type="button" disabled={state.busy} onClick={() => void retrySubmission()}>{t('workbench.retrySubmission')}</button>
        </div> : null}
        <div style={{ position: 'relative', display: 'flex', flex: 1, minHeight: 0 }}>
        <ThreadPrimitive.Viewport className="wb-scroll wb-aui-viewport aui-viewport" autoScroll turnAnchor="bottom" scrollToBottomOnRunStart={false}>
          <div className={showThread ? 'wb-thread' : 'wb-landing'}>
            {activeId && !snapshot ? <div className="wb-blank">{state.error ? <div role="alert">{errorText(state.error)}
              <button type="button" onClick={store.reconnect}>{t('workbench.loadRetry')}</button></div> : <Spinner />}</div> : <>
              {!showThread ? <>
                <header className="wb-landing-intro">
                  <h1 className="wb-landing-title">{t('workbench.homeTitle')}</h1>
                  <p>{t('workbench.homeDescription')}</p>
                </header>
                <div className="wb-composer-band wb-chat-home-composer">{composer}</div>
              </> : null}
              {projected.length ? <ConversationChartScope.Provider value={active?.id}>
                <ConversationThread messages={projected} tools={snapshot?.tools ?? []} pendingCallId={pending?.id} paused={state.connection !== 'connected'}
                onShare={(messageId) => {
                  // The row's share icon ticks the half it belongs to — an answer's icon picks the
                  // answer, not the question above it.
                  const one = snapshot?.items.find((item) => item.id === messageId)
                  if (!one?.turnId || one.role === 'reasoning') return
                  const unit = one.role === 'user' ? `q:${one.turnId}` : `a:${one.turnId}`
                  setSelecting(true)
                  setPicked((current) => current.has(unit) ? current : new Set(current).add(unit))
                }}
                selection={selecting ? { picked, toggle: (id) => setPicked((current) => {
                  const next = new Set(current)
                  if (next.has(id)) next.delete(id)
                  else next.add(id)
                  return next
                }) } : undefined}
                onShowQuestion={() => setQuestionReveal((value) => value + 1)}
                onOpenPage={(reference) => void openPageReference(reference)} onRate={(id, value) => void rate(id, value)}
                onReuse={() => composerRef.current?.focus()} onQuote={inFlight || state.busy ? undefined : (message) => {
                  runtime.thread.composer.setQuote({ messageId: message.id, text: message.content })
                  composerRef.current?.focus()
                }} />
              </ConversationChartScope.Provider> : null}
              {!inFlight && !state.busy && !state.submission && suggestions.length ? <div className="wb-starters">
                {!showThread ? <h2 className="wb-starters-title">{t('workbench.homeStarters')}</h2> : null}
                <ThreadPrimitive.Suggestions>{() => <SuggestionPrimitive.Trigger send={false} clearComposer className="wb-starter"
                  onClick={() => composerRef.current?.focus()}><SuggestionPrimitive.Title /></SuggestionPrimitive.Trigger>}</ThreadPrimitive.Suggestions>
              </div> : null}
              {sending || running ? <div className="wb-stream-status" data-state={running ? turn?.status : 'submitting'} role="status" aria-live="polite">
                <span className="wb-stream-marker" aria-hidden="true"><span /><span /><span /></span>
                <span>{!running ? t('workbench.submitting') : state.connection !== 'connected' ? t('workbench.streamPaused') : turn?.status === 'queued'
                  ? snapshot?.tools.some((tool) => tool.turnId === turn.id && tool.name === 'ask_user' && tool.status === 'ok')
                    ? t('workbench.questionResume') : t('workbench.waitingExecution')
                  : emptyTurn ? t('workbench.working') : t('workbench.streamGenerating')}</span>
              </div> : null}
              {!sending && turn && ['failed', 'cancelled', 'interrupted'].includes(turn.status) ? <p className="wb-turn-state aui-turn-status" data-state={turn.status} role="status">
                {turn.status === 'cancelled' ? t('workbench.executionCancelled') : turn.status === 'interrupted' ? t('workbench.executionInterrupted') : turn.errorMessage || t('workbench.executionFailed')}
              </p> : null}
            </>}
          </div>
          <ThreadPrimitive.ScrollToBottom className="wb-scroll-to-bottom" aria-label={t('workbench.scrollToBottom')} title={t('workbench.scrollToBottom')}>
            <ChevronDownIcon size={16} />
          </ThreadPrimitive.ScrollToBottom>
        </ThreadPrimitive.Viewport>
        </div>
        <SelectionToolbarPrimitive.Root className="wb-selection-toolbar" role="toolbar" aria-label={t('workbench.quoteSelection')}>
          <SelectionToolbarPrimitive.Quote className="wb-selection-quote" onClick={() => composerRef.current?.focus()}>{t('workbench.quoteSelection')}</SelectionToolbarPrimitive.Quote>
        </SelectionToolbarPrimitive.Root>
        {pending ? <QuestionPanel key={`${pending.id}:${pending.version}`} scope={scope} question={pending} reveal={questionReveal} cancelling={stopping || Boolean(turn?.cancelRequestedAt)}
          busy={questionBlock !== null} phase={questionPhase}
          request={state.interaction} error={state.requestError ? errorText(state.requestError) : undefined}
          onAnswer={(answer) => void respond(pending, 'answer', answer)} onSkip={() => void respond(pending, 'skip')}
          onRetry={retryable ? () => {
            const request = store.getState().interaction
            if (request && interactionMatchesQuestion(request, pending)) void respond(pending, request.action, request.content)
          } : undefined}
          onReconnect={state.connection === 'reconnecting' || state.connection === 'disconnected' ||
            !isVersionedQuestion(pending) || state.requestError ? store.reconnect : undefined}
          onCancel={!stopping && !turn?.cancelRequestedAt ? () => void stop() : undefined} /> : null}
          {selecting ? <div className="wb-composer-band"><ShareBar count={picked.size}
          total={selectableUnits.length}
          onToggleAll={() => setPicked(picked.size === selectableUnits.length ? new Set() : new Set(selectableUnits))}
          onCancel={() => { setSelecting(false); setPicked(new Set()) }}
          onNext={() => setShareOpen(true)} /></div>
          : showThread ? <div className="wb-composer-band" hidden={Boolean(pending)}>{composer}</div> : null}
      </ThreadPrimitive.Root>
      {artifactOnly ? <section className="aui-artifact-route">
        {artifactRoute ? <ArtifactBody documentId={artifactRoute} scope={scope} homeKey={homeKey} />
          : <PagePicker pages={pages} loading={documents.isPending} error={documents.error}
            onRetry={() => void documents.refetch()} onPick={openArtifact} />}
      </section> : null}
    </WorkPane>
    {deleteTarget ? <Modal open title={t('workbench.deleteTitle')} onClose={() => { if (!deleteRequest.current) setDeleteTarget(null) }}
      footer={<><Button variant="ghost" disabled={remove.isPending} onClick={() => setDeleteTarget(null)}>{t('common.cancel')}</Button>
        <Button variant="danger" loading={remove.isPending} disabled={remove.isPending} onClick={confirmDelete}>{t('common.delete')}</Button></>}>
      <p>{t('workbench.deleteHint', { title: deleteTarget.title })}</p>
      {remove.isError ? <p role="alert">{errorText(remove.error)}</p> : null}
    </Modal> : null}
    {shareOpen && activeId ? <ShareDialog conversationId={activeId} scope={scope}
      // What the text itself carries. The toggle below governs tool payloads; a SQL block written
      // into the answer is prose, and it goes with the prose — so the dialog says so out loud.
      sqlBlocks={(snapshot?.items ?? [])
        .filter((one) => one.turnId && picked.has(`${one.role === 'user' ? 'q' : 'a'}:${one.turnId}`))
        .reduce((total, one) => total + sqlBlockCount(one.content), 0)}
      messages={(snapshot?.items ?? [])
        .filter((one) => one.turnId && picked.has(`${one.role === 'user' ? 'q' : 'a'}:${one.turnId}`))}
      onClose={() => { setShareOpen(false); setSelecting(false); setPicked(new Set()) }} /> : null}
    <ScratchpadDialog open={scratchOpen} onClose={() => setScratchOpen(false)} conversationId={activeId} initialScope={scratchScope} />
  </AssistantRuntimeProvider>
}

function readStorage(storage: Storage, key: string): string {
  try { return storage.getItem(key) ?? '' } catch { return '' }
}
function writeStorage(storage: Storage, key: string, value: string) {
  try { if (value) storage.setItem(key, value); else storage.removeItem(key) } catch {}
}
