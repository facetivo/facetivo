import './chat-content.css'
import { newID } from '@console/lib/id'
import { collectPages } from '@console/lib/pages'
import { lazy, Suspense, useCallback, useEffect, useId, useMemo, useRef, useState } from 'react'
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, Navigate, useLocation, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { AssistantRuntimeProvider, SelectionToolbarPrimitive, SuggestionPrimitive, ThreadPrimitive, useExternalStoreRuntime } from '@assistant-ui/react'
import { Button, IconButton, InfoTip, Spinner } from '@console/components/ui'
import { ArrowUpRightIcon, ChevronDownIcon, ClockIcon, PanelRightIcon, PlusIcon, RobotIcon, ShareIcon, WorkbenchIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import type { BriefSummary, ChatMessage, Preset } from '@console/types'
import { press } from '@console/lib/analytics'
import { localizedList, localizedText } from '@console/lib/text'
import { ApiError, workbenchApi as api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { OutboundChannels } from '../integrations/OutboundChannels'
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
import { ResourceDirectoryLink } from '../../components/ResourceDirectory'
import { ConversationHistory } from './ConversationHistory'
import { conversationDraftKey, hasConversationDraft } from './state/conversationDraft'
import { useConversations } from './state/useConversations'
import { useDraftTarget } from './state/useDraftTarget'
import { useThreadPosition } from './state/useThreadPosition'
import { nextPage, useLoaded } from '../../paging'
import { AgentShortcuts } from './AgentShortcuts'
import { WorkPane, usePaneOpen } from '../shell/Pane'
import { spaceHref, useSpace } from '../../state/space'
import { workspaceRouteID } from '../../routing/workspaceUrl'
import { ConversationThread } from './thread/ConversationThread'
import { QuestionPanel, questionDraftKey, type ModelChoice } from './composer/ChatControls'
import ChatComposer, { type StagedPreset } from './composer/ChatComposer'
import { ToolAuthorization } from './composer/ToolAuthorization'
import { externalToolKeys } from '../external-tools/externalToolsModel'
import { MAX_BRIEFS_PER_MESSAGE } from './composer/HandbookPicker'
import { artifactDashboardKey, useArtifactWorkspace } from './artifacts/useArtifactWorkspace'
import { artifactAt, withMessageDashboard, withoutMessageDashboard } from './artifacts/artifactReference'
import { dashboardDraftQueryKey } from '../dashboards/model/dashboard'
import { ConversationChartScope } from '../../chart-spec/render/ConversationChartScope'
import { convertProjectedMessage, dashboardArtifact, projectConversation, submissionText } from './state/conversationProjection'
import type { RichComposerHandle } from './composer/RichComposer'
import {
  conversationSpaceKey, getConversationStore, answerBlock, interactionMatchesQuestion, isVersionedQuestion, makeOptimistic, turnIsActive, useConversationStore,
  type ConversationState, type ConversationStore, type PendingSubmission,
} from './state/conversationStore'

type DraftBrief = Pick<BriefSummary, 'id' | 'title' | 'version'>
const ArtifactDashboard = lazy(() => import('../dashboards/board/DashboardPage').then(({ DashboardPage }) => ({ default: DashboardPage })))

// A fenced block that says it is SQL, counted rather than interpreted: the point is to tell somebody
// "this answer contains queries" before they hand it to a reader, not to rewrite their answer.
const SQL_FENCE = /^```\s*(sql|mysql|postgres|postgresql|clickhouse|hive|spark|trino|starrocks)\b/gim

function sqlBlockCount(content: string): number {
  return content.match(SQL_FENCE)?.length ?? 0
}

export function ChatPage() {
  const conversationId = workspaceRouteID(useParams().conversationId)
  const location = useLocation()
  const space = useSpace()
  const { user } = useAuth()
  const scope = `${user!.id}:${space.key}`
  const { store, state } = useConversationStore(scope, conversationId ?? null)
  const targetSpace = state.snapshot ? conversationSpaceKey(state.snapshot.conversation.groupId) : space.key
  if (targetSpace !== space.key) {
    return <Navigate to={{
      pathname: spaceHref(targetSpace, `/c/${encodeURIComponent(conversationId!)}`),
      search: location.search,
      hash: location.hash,
    }} state={location.state} replace />
  }
  return <ConversationPage key={`${scope}:${conversationId ?? 'new'}`} scope={scope} activeId={conversationId ?? null} store={store} state={state} />
}


function ConversationPage({ scope, activeId, store, state }: {
  scope: string; activeId: string | null; store: ConversationStore; state: ConversationState
}) {
  const { t, errorText, fieldText, locale, relative } = useI18n()
  const { push } = useToast()
  const { user } = useAuth()
  const space = useSpace()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { phone, shellWidth, railWidth, artifactsExpanded, setArtifactsExpanded } = useShell()
  useEffect(() => () => setArtifactsExpanded(false), [setArtifactsExpanded])
  const snapshot = state.snapshot
  const active = snapshot?.conversation ?? null
  const turn = snapshot?.turn
  const pending = snapshot?.pending ?? null
  const oauth = pending?.kind === 'oauth' ? pending : null
  const [questionReveal, setQuestionReveal] = useState(0)
  const inFlight = turnIsActive(turn)
  const running = turn?.status === 'queued' || turn?.status === 'running'
  const [historyOpen, setHistoryOpen] = usePaneOpen('chat', false)
  const [search, setSearch] = useSearchParams()
  const artifactRoute = search.get('artifact')
  const conversationHref = (id: string, settings = false) => {
    const next = new URLSearchParams(search)
    if (settings) next.set('settings', 'outbound')
    else next.delete('settings')
    return space.href(`/c/${encodeURIComponent(id)}${next.size ? `?${next}` : ''}`)
  }
  const linkedOutbound = search.get('settings') === 'outbound'
  const [outboundOpen, setOutboundOpen] = useState(false)
  const closeOutbound = () => {
    setOutboundOpen(false)
    if (materialized.current) { openMaterialized(false); return }
    if (linkedOutbound) setSearch((previous) => {
      const next = new URLSearchParams(previous)
      next.delete('settings')
      return next
    }, { replace: true })
  }
  const [narrow, setNarrow] = useState(() => window.innerWidth < 768)
  const draftKey = conversationDraftKey(scope, activeId)
  const briefKey = `${draftKey}:briefs`
  const [briefs, setBriefs] = useState(() => readBriefDraft(briefKey))
  useEffect(() => writeBriefDraft(briefKey, briefs), [briefKey, briefs])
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
  const notifyError = (error: unknown) => push('error', t('workbench.turnFailed'), fieldText(error).briefIds || errorText(error))
  const homeKey = space.personal ? '' : space.key
  const conversations = useConversations()
  const threads = useMemo(() => conversations.data?.pages.flatMap((page) => page.items) ?? [], [conversations.data])
  const providers = useQuery({
    queryKey: ['providers', 'all'], queryFn: () => collectPages((page, pageSize) => api.listProviders({ page, pageSize })),
  })
  // The agents this space offers as a way to start a thread. Read once per space, not per keystroke.
  const agentChoices = useInfiniteQuery({
    queryKey: ['agents', 'chat', homeKey, scope],
    queryFn: ({ pageParam }) => api.listAgents({ home: homeKey, page: pageParam, pageSize: 50 }),
    initialPageParam: 1, getNextPageParam: nextPage, enabled: !activeId,
  })
  const agents = useLoaded(agentChoices.data)
  const moreAgents = agentChoices.hasNextPage ? {
    loading: agentChoices.isFetchingNextPage,
    failed: agentChoices.isFetchNextPageError,
    load: () => void agentChoices.fetchNextPage({ cancelRefetch: false }),
  } : undefined
  const choices = useMemo<ModelChoice[]>(() => (providers.data ?? []).filter((provider) => provider.enabled)
    .flatMap((provider) =>
      provider.models
        .filter((model) => model.enabled && model.purpose !== 'utility')
        .map((model) => ({ providerId: provider.id, providerName: provider.name, model })),
    ), [providers.data])
  const draftTarget = useDraftTarget(activeId ? null : `${draftKey}:target`, Boolean(draft.trim()), agents, choices, threads[0])
  const { pickedAgent, setPickedAgent, draftContext, draftEffort } = draftTarget
  const current = active ? choices.find((choice) => choice.providerId === active.providerId && choice.model.id === active.modelId) ?? null : draftTarget.current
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
  const conversationId = active?.id
  useEffect(() => {
    if (!conversationId) return
    void queryClient.invalidateQueries({ queryKey: ['conversations', homeKey] })
  }, [conversationId, active?.title, active?.version, homeKey, queryClient])

  const [titleDraft, setTitleDraft] = useState('')
  const cancelledTitle = useRef(false)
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
  const applyChoice = async (choice: ModelChoice, contextWindow: number, reasoningEffort: ReasoningEffort) => {
    if (inFlight || state.submission || !store.acquire()) return
    try {
      if (active) {
        await api.updateConversation(active.id, {
          providerId: choice.providerId, modelId: choice.model.id, contextWindow, reasoningEffort, expectedVersion: active.version,
        })
        store.reconnect()
      } else draftTarget.pickModel(choice, contextWindow, reasoningEffort)
    } catch (error) { notifyError(error) } finally { store.release() }
  }

  const presets = usePresets(activeId, homeKey, scope, pickedAgent?.id)
  const stagedKey = `${draftKey}:presets`
  const [staged, setStaged] = useState<StagedPreset[]>(() => readStagedPresets(stagedKey))
  useEffect(() => writeStorage(sessionStorage, stagedKey, staged.length ? JSON.stringify(staged) : ''), [stagedKey, staged])
  const stagePreset = (item: StagedPreset) => setStaged((previous) => [...previous.filter((one) => one.key !== item.key &&
    !(item.action === 'install' && item.kind === 'playbook' && one.action === 'install' && one.kind === 'playbook')), item])
  const toggleBrief = ({ id, title, version }: DraftBrief) => setBriefs((previous) => {
    if (previous.some((one) => one.id === id)) return previous.filter((one) => one.id !== id)
    return previous.length < MAX_BRIEFS_PER_MESSAGE ? [...previous, { id, title, version }] : previous
  })
  const stageCommand = async (line: string) => {
    const answer = await presets.run(line)
    if (!answer) return false
    if (!mounted.current) return true
    if (answer.ok) {
      stagePreset({ action: answer.action, key: answer.key, title: answer.title, kind: answer.kind })
    } else push('error', t('workbench.presetUnknown'), answer.key)
    if (mounted.current && draftRef.current.trim() === line.trim()) setDraft('')
    return true
  }
  const pickCommand = async (line: string) => {
    if (inFlight || state.submission || !store.acquire()) return
    try { await stageCommand(line) } catch (error) { if (mounted.current) notifyError(error) } finally { store.release() }
  }
  const dropPreset = async (preset: Preset) => {
    if (inFlight || state.submission || !store.acquire()) return
    try {
      if (activeId) await presets.apply('drop', preset.key)
      else stagePreset({ action: 'drop', key: preset.key, title: preset.title, kind: preset.kind })
    } catch (error) { notifyError(error) } finally { store.release() }
  }

  const postSubmission = async (submission: PendingSubmission) => {
    const id = submission.conversationId!
    const target = getConversationStore(scope, id)
    target.dispatch({ type: 'requestError', error: null })
    target.dispatch({ type: 'submission', submission })
    if (target.getState().optimistic?.id !== submission.clientMessageId) {
      target.dispatch({ type: 'optimistic', message: makeOptimistic(id, submission.clientMessageId, submission.content, submission.briefs) })
    }
    try {
      const result = await api.submitConversationTurn(id, {
        clientMessageId: submission.clientMessageId, content: submission.content,
        ...(submission.briefs?.length ? { briefIds: submission.briefs.map((one) => one.id) } : {}),
      })
      target.dispatch({ type: 'ack', ...result })
      // The turn exists now, so this is the moment to read it: the stream that was open before the
      // send ended on the server's own "nothing to follow" frame. Follow it without announcing a
      // reconnect — the request that created the turn just succeeded.
      target.follow()
      if (!activeId && mounted.current) writeStorage(sessionStorage, conversationDraftKey(scope, id), draftRef.current)
    } catch (error) {
      if (error instanceof ApiError && error.status < 500 && target.getState().submission?.clientMessageId === submission.clientMessageId) {
        target.dispatch({ type: 'submission', submission: null })
        target.dispatch({ type: 'optimistic', message: null })
        const key = conversationDraftKey(scope, id)
        const text = withoutMessageDashboard(submission.content)
        if (mounted.current && !draftRef.current) setDraft(text)
        if (!readStorage(sessionStorage, key)) writeStorage(sessionStorage, key, mounted.current ? draftRef.current || text : text)
        if (submission.briefs?.length) {
          writeBriefDraft(`${key}:briefs`, submission.briefs)
          if (activeId && mounted.current) setBriefs(submission.briefs)
        }
        target.dispatch({ type: 'requestError', error })
      }
      notifyError(error)
      target.reconnect()
    } finally {
      if (!activeId) {
        if (store.getState().submission?.clientMessageId === submission.clientMessageId) store.dispatch({ type: 'submission', submission: null })
        if (store.getState().optimistic?.id === submission.clientMessageId) store.dispatch({ type: 'optimistic', message: null })
        if (mounted.current) navigate(conversationHref(id))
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
    ? providers.data?.find((one) => one.id === executionTarget.providerId)?.models.find((one) => one.id === executionTarget.modelId)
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

  const materialized = useRef<Conversation | null>(null)
  const createFromComposer = async () => {
    if (!pickedAgent && !current) throw new Error(t('workbench.noModels'))
    const model = pickedAgent
      ? { agentId: pickedAgent.id, providerId: pickedAgent.providerId, modelId: pickedAgent.modelId,
          contextWindow: pickedAgent.contextWindow, reasoningEffort: pickedAgent.reasoningEffort }
      : { providerId: current!.providerId, modelId: current!.model.id, contextWindow: draftContext, reasoningEffort: draftEffort }
    return (await api.createConversation({ groupId: homeKey, ...model })).conversation
  }
  const persistOutboundDraft = async () => {
    if (materialized.current) return materialized.current.id
    if (uploads.current.size) throw new Error(t('workbench.uploadingPictures'))
    materialized.current = await createFromComposer()
    void queryClient.invalidateQueries({ queryKey: ['conversations', homeKey] })
    return materialized.current.id
  }
  const openMaterialized = (settings: boolean) => {
    if (!mounted.current || !materialized.current) return
    const { id } = materialized.current
    const savedKey = conversationDraftKey(scope, id)
    writeStorage(sessionStorage, savedKey, draftRef.current)
    writeBriefDraft(`${savedKey}:briefs`, briefs)
    writeStorage(sessionStorage, `${savedKey}:presets`, staged.length ? JSON.stringify(staged) : '')
    setDraft('')
    writeBriefDraft(briefKey, [])
    writeStorage(sessionStorage, stagedKey, '')
    navigate(conversationHref(id, settings))
  }

  const send = async (content: string) => {
    const text = content.trim()
    if (uploads.current.size || /\[\[img:upload:/.test(text)) {
      if (!draftRef.current) setDraft(content)
      return
    }
    // An agent brings its own model, so a thread started from one needs no model picked by hand.
    if (!text || outboundOpen || linkedOutbound || inFlight || state.submission || (activeId && (!snapshot || state.connection !== 'connected'))) return
    if (!current && !pickedAgent) {
      if (!draftRef.current) setDraft(content)
      return
    }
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
      const references = briefs.map((one) => ({ ...one, href: space.href(`/handbook/${encodeURIComponent(one.id)}?tab=briefs`) }))
      const content = withMessageDashboard(text, artifactAt(artifactRoute))
      store.dispatch({ type: 'optimistic', message: makeOptimistic(id ?? '', clientMessageId, content, references) })
      if (!id) {
        const created = materialized.current ?? await createFromComposer()
        if (mounted.current) setPickedAgent(null)
        id = created.id
        const snapshot = await api.conversationSnapshot(id)
        getConversationStore(scope, id).dispatch({ type: 'snapshot', snapshot })
      }
      for (const preset of staged) {
        if (preset.action === 'drop') await api.dropPreset(id, preset.key)
        else await api.installPreset(id, preset.key)
      }
      if (mounted.current) setStaged([])
      void queryClient.invalidateQueries({ queryKey: ['presets', 'installed', id] })
      const submission = { clientMessageId, content, conversationId: id, briefs: references }
      store.dispatch({ type: 'submission', submission })
      if (references.length) {
        writeBriefDraft(briefKey, [])
        if (mounted.current) setBriefs([])
      }
      await postSubmission(submission)
    } catch (error) {
      store.dispatch({ type: 'optimistic', message: null })
      if (mounted.current) {
        if (!draftRef.current) setDraft(text)
        if (!activeId && id) {
          writeStorage(sessionStorage, conversationDraftKey(scope, id), draftRef.current)
          writeBriefDraft(`${conversationDraftKey(scope, id)}:briefs`, briefs)
          navigate(conversationHref(id))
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
  const { viewportRef, restorePosition, autoScroll, resumeFollow } = useThreadPosition(scope, activeId, Boolean(snapshot))
  const agentName = pickedAgent && localizedText(pickedAgent.name, pickedAgent.defaultLocale, locale)
  const agentDescription = pickedAgent && localizedText(pickedAgent.description, pickedAgent.defaultLocale, locale)
  const starters = localizedList(active?.starters ?? pickedAgent?.starters,
    active?.agentDefaultLocale ?? pickedAgent?.defaultLocale ?? 'en', locale)
  const suggestions = projected.length ? [] : starters.map((prompt) => ({ prompt }))
  const runtime = useExternalStoreRuntime({
    messages: projected, convertMessage: convertProjectedMessage,
    isRunning: Boolean(running), isLoading: Boolean(activeId && !snapshot),
    isSendDisabled: outboundOpen || linkedOutbound || uploading || state.busy || Boolean(state.submission) || inFlight || (!current && !pickedAgent) || Boolean(activeId && (!snapshot || state.connection !== 'connected')),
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
  const focusDraftEnd = () => {
    richRef.current?.focus()
    requestAnimationFrame(() => {
      if (document.activeElement === composerRef.current) richRef.current?.caretAtEnd()
    })
  }
  const reuseInput = (text: string) => {
    const currentText = draftRef.current
    setDraft(currentText.trim() ? `${currentText}\n${text}` : text)
    focusDraftEnd()
  }
  const linkedContext = useId()
  const linkedContextId = active?.externalThread ? linkedContext : undefined
  const [scratchOpen, setScratchOpen] = useState(false)
  const [scratchScope, setScratchScope] = useState<'memory' | 'note'>('memory')
  const outboundAgentId = activeId ? active?.agentId : pickedAgent?.id
  const prefix = draft.startsWith('/') && !draft.includes(' ') ? draft.slice(1) : null
  const commandItems = prefix === null ? [] : presets.available.filter((preset) => preset.key.startsWith(prefix))
  const composer = <ChatComposer
    landing={!showThread}
    descriptionId={linkedContextId}
    onDraft={setDraft} inputRef={composerRef} richRef={richRef} draft={draft} pending={pending} busy={state.busy || Boolean(state.submission)} uploading={uploading}
    inFlight={inFlight} running={Boolean(running)} stopping={stopping}
    cancelRequested={Boolean(turn?.cancelRequestedAt)}
    commands={commandItems} availablePresets={presets.available} onCommand={(line) => void pickCommand(line)}
    installed={presets.installed} defaults={presets.defaults} defaultBriefs={presets.defaultBriefs} onDropPreset={(preset) => void dropPreset(preset)}
    onStagePreset={(preset) => stagePreset({ action: 'install', key: preset.key, title: preset.title, kind: preset.kind })}
    staged={staged} onUnstage={(preset) => setStaged((previous) => previous.filter((one) => one !== preset))}
    home={homeKey} briefs={briefs} onToggleBrief={toggleBrief} onRemoveBrief={(id) => setBriefs((previous) => previous.filter((one) => one.id !== id))}
    onOpenMemory={(scope) => { setScratchScope(scope); setScratchOpen(true) }}
    onOpenOutbound={!activeId || (active && active.createdBy === user?.id) ? () => setOutboundOpen(true) : undefined}
    onAddImages={(files) => void addImages(files)}
    agents={activeId ? undefined : agents} agent={pickedAgent}
    moreAgents={moreAgents}
    onPickAgent={(next) => setPickedAgent(next)}
    context={snapshot?.context} choices={choices} current={current} fallbackLabel={active?.modelId}
    targetStatus={draftTarget.missing ? t((draftTarget.missing === 'agent' ? agentChoices.isPending : providers.isPending)
      ? 'workbench.resourcesWait' : 'workbench.reselectDraftTarget') : undefined}
    modelsLoading={providers.isFetching && !providers.data}
    modelsError={providers.isError && !providers.data ? errorText(providers.error) : undefined}
    onRetryModels={() => void providers.refetch()}
    contextWindow={active?.contextWindow ?? draftContext} effort={active?.reasoningEffort ?? draftEffort}
    pickerDisabled={state.busy || inFlight || Boolean(state.submission) || Boolean(activeId && !snapshot)}
    onPickModel={(choice, context, effort) => void applyChoice(choice, context, effort)}
    onSubmit={() => void runtime.thread.composer.send()} hasConversation={Boolean(activeId)} />

  const artifacts = useArtifactWorkspace({ scope, homeKey, route: artifactRoute, setNarrow,
    setSearch, shellWidth, railWidth,
    historyWidth: activeId && historyOpen ? 20 * parseFloat(getComputedStyle(document.documentElement).fontSize) : 0,
    collapse: () => setArtifactsExpanded(false) })
  const { documents, dashboards, openTab, strip, openArtifact, newTab, closeTab } = artifacts
  const seenDashboardTools = useRef(new Set<string>())
  useEffect(() => {
    const updated = new Set<string>()
    for (const { tool } of projected) {
      if (!tool || seenDashboardTools.current.has(tool.id)) continue
      const result = dashboardArtifact(tool)
      if (!result) continue
      seenDashboardTools.current.add(tool.id)
      if (result.groupId === undefined || (result.groupId ?? '') === homeKey) updated.add(result.artifact.id)
    }
    if (updated.size > 0) void queryClient.invalidateQueries({ queryKey: ['dashboards'] })
    for (const id of updated) {
      void queryClient.invalidateQueries({ queryKey: ['dashboard', homeKey, id] })
      void queryClient.invalidateQueries({ queryKey: dashboardDraftQueryKey(id) })
      void queryClient.invalidateQueries({ queryKey: artifactDashboardKey(scope, id) })
    }
  }, [projected, queryClient, homeKey, scope])
  useEffect(() => {
    if (narrow || !artifacts.open) setArtifactsExpanded(false)
  }, [narrow, artifacts.open, setArtifactsExpanded])

  const openPageReference = async (reference: string) => {
    try {
      if (/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(reference)) {
        const { document } = await api.getDocument(reference)
        if (!mounted.current) return
        if ((document.groupId ?? '') === homeKey) openArtifact({ kind: 'document', id: document.id })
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
      if (page) openArtifact({ kind: 'document', id: page.id })
      else push('error', t('workbench.artifactNotFound'))
    } catch (error) { if (mounted.current) notifyError(error) }
  }
  const openDashboardReference = (id: string, groupId?: string | null) => {
    const artifact = artifactAt(`dashboard:${id}`)
    if (!artifact) return
    if (groupId !== undefined && (groupId ?? '') !== homeKey) {
      navigate(spaceHref(groupId ?? '', `/dashboard/${encodeURIComponent(artifact.id)}`))
      return
    }
    openArtifact(artifact)
  }
  const artifactOnly = narrow && artifactRoute !== null
  const visibleArtifact = artifactRoute !== null ? artifactAt(artifactRoute) : openTab?.artifact
  const artifactHref = visibleArtifact ? space.href(`/${visibleArtifact.kind === 'dashboard' ? 'dashboard' : 'doc'}/${encodeURIComponent(visibleArtifact.id)}`) : undefined
  const artifactContent = visibleArtifact?.kind === 'dashboard' ? <Suspense fallback={<Spinner />}>
    <ArtifactDashboard key={`${scope}:${visibleArtifact.id}`} boardId={visibleArtifact.id} embedded />
  </Suspense> : visibleArtifact?.kind === 'document' ? <ArtifactBody documentId={visibleArtifact.id} scope={scope} homeKey={homeKey}
    readOnly={phone} showOpenDocument={artifactOnly} /> : <PagePicker documents={documents} dashboards={dashboards} onPick={openArtifact} />
  const emptyTurn = inFlight && !snapshot?.items.some((message) => message.turnId === turn?.id && message.role !== 'user' && (message.content || message.reasoning)) && !snapshot?.tools.some((tool) => tool.turnId === turn?.id)
  const artifactHeading = useRef<HTMLHeadingElement>(null)
  const artifactTrigger = useRef<HTMLButtonElement>(null)
  const previousArtifactOnly = useRef(artifactOnly)
  useEffect(() => {
    if (previousArtifactOnly.current === artifactOnly) return
    previousArtifactOnly.current = artifactOnly
    if (artifactOnly) artifactHeading.current?.focus({ preventScroll: true })
    else if (narrow) artifactTrigger.current?.focus({ preventScroll: true })
  }, [artifactOnly, narrow])
  const connectionLabel = state.connection === 'reconnecting' ? t('workbench.reconnecting')
    : state.connection === 'disconnected' ? t('workbench.disconnected') : ''

  const questionBlock = answerBlock({ question: pending, turn, connection: state.connection, busy: state.busy, stopping })
  const questionPhase = state.interaction ? state.busy ? 'submitting' : 'unconfirmed'
    : state.requestError ? 'rejected' : 'ready'
  const retryable = pending && state.interaction && interactionMatchesQuestion(state.interaction, pending)
    ? state.interaction : null
  return <AssistantRuntimeProvider runtime={runtime}>
    <WorkPane label={t('workbench.history')} listHref={space.href('/history')} className="wb-chat-pane"
      detailBack={artifactOnly ? { label: t('workbench.backToConversation'), onClick: artifacts.close } : undefined}
      headVariant={activeId ? 'workspace' : 'page'}
      auxiliary={artifacts.open && !narrow ? <>
      <div className="wb-resize wb-pane-divider" role="separator" aria-orientation="vertical" aria-label={t('workbench.resizeArtifacts')} tabIndex={0}
        onPointerDown={artifacts.resize} onKeyDown={(event) => {
          const step = event.key === 'ArrowLeft' ? 24 : event.key === 'ArrowRight' ? -24 : 0
          if (step) { event.preventDefault(); artifacts.resizeKey(step) }
        }} />
      <ArtifactsPanel width={artifacts.width} expanded={artifactsExpanded} tabs={strip} activeId={openTab?.id ?? null}
        onActivate={artifacts.setActiveTab} onCloseTab={closeTab} onNewTab={newTab} onToggleExpanded={() => {
          if (!artifactsExpanded) press('chat.artifact.open')
          setArtifactsExpanded(!artifactsExpanded)
        }} onClose={artifacts.close}
        artifactHref={artifactHref}>
        {artifactContent}
      </ArtifactsPanel>
    </> : null}
      expanded={artifactsExpanded && !narrow}
      detailSelected open={historyOpen && !artifacts.hideHistory} onOpenChange={(open) => {
        if (open && artifacts.hideHistory) artifacts.close()
        setHistoryOpen(open)
      }}
      head={artifactOnly ? <h1 className="wb-page-title" ref={artifactHeading} tabIndex={-1}>{t('workbench.artifacts')}</h1> : active ? <>
        <input className="wb-title wb-resource-title" value={titleDraft} title={titleDraft} aria-label={t('workbench.renameTitle')} spellCheck={false}
          onFocus={() => { cancelledTitle.current = false }}
          onChange={(event) => setTitleDraft(event.target.value)} onBlur={commitTitle} onKeyDown={(event) => {
            if (event.nativeEvent.isComposing) return
            if (event.key === 'Enter') event.currentTarget.blur()
            if (event.key === 'Escape') { cancelledTitle.current = true; setTitleDraft(active.title); event.currentTarget.blur() }
          }} />
        {linkedContextId && <InfoTip label={t('workbench.linkedChannel')} descriptionId={linkedContextId}>
          {t('workbench.externalThreadContext')}
        </InfoTip>}
        {active.agentName ? <span className="wb-agent-chip"><RobotIcon size={12} /><span title={active.agentName}>{active.agentName}</span></span> : null}
      </> : <h1 className={activeId ? 'wb-resource-title' : 'wb-page-title'}>{t(activeId ? 'workbench.contextConversation' : 'nav.conversations')}</h1>}
      action={artifactOnly ? null : activeId ? <>
        <IconButton label={t('workbench.new')} onClick={() => navigate(space.href())}><PlusIcon size={16} /></IconButton>
        <IconButton label={t('shared.title')} onClick={() => { press('chat.share'); setShareOpen(true) }}><ShareIcon size={16} /></IconButton>
        <IconButton ref={artifactTrigger} label={narrow ? t('workbench.openAttachments') : artifacts.open ? t('workbench.collapseArtifacts') : t('workbench.expandArtifacts')}
          aria-pressed={narrow ? undefined : artifacts.open}
          onClick={() => {
            if (narrow) {
              artifacts.setOpen(true)
              return
            }
            artifacts.setOpen(!artifacts.open)
            if (artifacts.open) setArtifactsExpanded(false)
          }}
        ><PanelRightIcon size={16} /></IconButton>
      </> : <Link className="btn btn-secondary btn-sm wb-chat-history-link" to={space.href('/history')}
          aria-label={t('workbench.history')} title={t('workbench.history')}><ClockIcon size={16} /><span>{t('workbench.history')}</span></Link>}
      panel={activeId ? <ConversationHistory activeId={activeId} /> : undefined}>
      <ThreadPrimitive.Root className="wb-conversation wb-content-chat wb-aui-thread aui-thread" data-new={!activeId || undefined} data-stream-paused={state.connection !== 'connected' || undefined} style={artifactOnly ? { display: 'none' } : undefined}>
        {snapshot && connectionLabel ? <div className="wb-connection-state aui-connection" data-state={state.connection} role="status">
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
        <ThreadPrimitive.Viewport ref={viewportRef} className="wb-scroll wb-aui-viewport aui-viewport" autoScroll={showThread && autoScroll}
          turnAnchor="bottom" scrollToBottomOnInitialize={showThread && !restorePosition} scrollToBottomOnRunStart={false}>
          <div className={showThread ? 'wb-thread' : 'wb-landing'}>
            {activeId && !snapshot ? <div className="wb-blank wb-conversation-load">{state.error ? <>
              <p role="alert">{errorText(state.error)}</p>
              <Button size="sm" onClick={store.reconnect}>{t('workbench.loadRetry')}</Button>
            </> : <p role="status"><Spinner />{t('workbench.loadingConversation')}</p>}</div> : <>
              {!showThread ? <>
                <header className="wb-landing-intro">
                  <h2 className="wb-landing-title">{agentName || t('workbench.homeTitle')}</h2>
                  <p>{agentDescription || t('workbench.homeDescription')}</p>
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
                onOpenPage={(reference) => void openPageReference(reference)} onOpenDashboard={openDashboardReference}
                onRate={(id, value) => void rate(id, value)}
                onReuse={pending ? undefined : reuseInput} onQuote={inFlight || state.busy ? undefined : (message) => {
                  runtime.thread.composer.setQuote({ messageId: message.id, text: message.content })
                  composerRef.current?.focus()
                }} />
              </ConversationChartScope.Provider> : null}
              {!inFlight && !state.busy && !state.submission && suggestions.length ? <div className="wb-starters">
                {!showThread ? <h2 className="wb-starters-title">{t('workbench.homeStarters')}</h2> : null}
                <ThreadPrimitive.Suggestions>{() => <SuggestionPrimitive.Trigger send={false} clearComposer={false} className="wb-starter"
                  onClick={focusDraftEnd}><span><SuggestionPrimitive.Title /></span><ArrowUpRightIcon size={14} /></SuggestionPrimitive.Trigger>}</ThreadPrimitive.Suggestions>
              </div> : null}
              {!showThread && <div className="wb-home-lists">
                {conversations.isError && !conversations.data && <div className="wb-home-error" role="alert">
                  {t('workbench.historyLoadFailed')}
                  <Button size="sm" onClick={() => void conversations.refetch()}>{t('common.retry')}</Button>
                </div>}
                {threads.length ? <section className="wb-chat-recent">
                  <div className="wb-home-section-head"><h2>{t('workbench.recentConversations')}</h2></div>
                  {threads.slice(0, 4).map((item) => <ResourceDirectoryLink key={item.id} href={space.href(`/c/${item.id}`)}
                    name={item.title} icon={<WorkbenchIcon size={17} />}
                    tag={hasConversationDraft(scope, item.id) ? t('workbench.unsentDraft') : undefined}
                    meta={<time dateTime={item.updatedAt}>{relative(item.updatedAt)}</time>} />)}
                </section> : null}
                {!pickedAgent && !state.busy && !state.submission && agents.length > 0 &&
                  <AgentShortcuts agents={agents} more={moreAgents} onPick={(next) => {
                    setPickedAgent(next)
                    composerRef.current?.focus()
                  }} />}
                {agentChoices.isError && !agentChoices.data && <div className="wb-home-error" role="alert">
                  {t('workbench.agentsLoadFailed')}
                  <Button size="sm" onClick={() => void agentChoices.refetch()}>{t('common.retry')}</Button>
                </div>}
              </div>}
              {sending || running ? <div className="wb-stream-status" data-state={running ? turn?.status : 'submitting'} role="status" aria-live="polite">
                <span className="wb-stream-marker" aria-hidden="true"><span /><span /><span /></span>
                <span>{!running ? t('workbench.submitting') : state.connection !== 'connected' ? t('workbench.streamPaused') : turn?.status === 'queued'
                  ? snapshot?.tools.some((tool) => tool.turnId === turn.id && tool.name === 'ask_user' && tool.status === 'ok')
                    ? t('workbench.questionResume') : t('workbench.waitingExecution')
                  : emptyTurn ? t('workbench.working') : t('workbench.streamGenerating')}</span>
              </div> : null}
              {!sending && turn && ['failed', 'cancelled', 'interrupted'].includes(turn.status) ? <p className="wb-turn-state aui-turn-status" data-state={turn.status} role="status">
                {turn.status === 'cancelled' ? t('workbench.executionCancelled') : turn.status === 'interrupted' ? t('workbench.executionInterrupted')
                  : turn.errorCode === 'context_window_exceeded' ? t('workbench.contextExceeded')
                    : turn.errorMessage || t('workbench.executionFailed')}
              </p> : null}
            </>}
          </div>
          {showThread && <ThreadPrimitive.ScrollToBottom onClick={resumeFollow} className="wb-scroll-to-bottom" aria-label={t('workbench.scrollToBottom')} title={t('workbench.scrollToBottom')}>
            <ChevronDownIcon size={16} />
          </ThreadPrimitive.ScrollToBottom>}
        </ThreadPrimitive.Viewport>
        </div>
        <SelectionToolbarPrimitive.Root className="wb-selection-toolbar" role="toolbar" aria-label={t('workbench.quoteSelection')}>
          <SelectionToolbarPrimitive.Quote className="wb-selection-quote" onClick={() => composerRef.current?.focus()}>{t('workbench.quoteSelection')}</SelectionToolbarPrimitive.Quote>
        </SelectionToolbarPrimitive.Root>
        {oauth ? <ToolAuthorization key={`${oauth.id}:${oauth.version}`} name={oauth.connectionName || t('externalTools.agentTitle')}
          disabled={questionBlock !== null} onStart={() => api.startExternalToolAuthorization(oauth.id, oauth.version!)}
          onRefresh={async () => {
            if (!activeId || !mounted.current) return true
            const refreshed = await api.conversationSnapshot(activeId)
            if (!mounted.current) return true
            store.dispatch({ type: 'snapshot', snapshot: refreshed })
            store.follow()
            void queryClient.invalidateQueries({ queryKey: externalToolKeys.authorizations })
            return refreshed.pending?.id !== oauth.id || refreshed.pending.version !== oauth.version
          }} onSkip={() => void respond(oauth, 'skip')} error={state.requestError ? errorText(state.requestError) : undefined} />
        : pending ? <QuestionPanel key={`${pending.id}:${pending.version}`} scope={scope} question={pending} reveal={questionReveal} cancelling={stopping || Boolean(turn?.cancelRequestedAt)}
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
      {artifactOnly ? <section className="aui-artifact-route">{artifactContent}</section> : null}
    </WorkPane>
    {shareOpen && activeId ? <ShareDialog conversationId={activeId} scope={scope}
      // What the text itself carries. The toggle below governs tool payloads; a SQL block written
      // into the answer is prose, and it goes with the prose — so the dialog says so out loud.
      sqlBlocks={(snapshot?.items ?? [])
        .filter((one) => one.turnId && picked.has(`${one.role === 'user' ? 'q' : 'a'}:${one.turnId}`))
        .reduce((total, one) => total + sqlBlockCount(one.content), 0)}
      messages={(snapshot?.items ?? [])
        .filter((one) => one.turnId && picked.has(`${one.role === 'user' ? 'q' : 'a'}:${one.turnId}`))}
      onSelectMessages={selectableUnits.length ? () => { setShareOpen(false); setSelecting(true) } : undefined}
      onClose={(published) => {
        setShareOpen(false)
        if (published) { setSelecting(false); setPicked(new Set()) }
      }} /> : null}
    <ScratchpadDialog open={scratchOpen} onClose={() => setScratchOpen(false)} conversationId={activeId} initialScope={scratchScope} />
    {(outboundOpen || linkedOutbound) && (!activeId || (active && active.createdBy === user?.id)) && <OutboundChannels
      owner={{ ownerId: active?.id ?? '', ownerType: 'conversation', name: active?.title ?? '' }} onClose={closeOutbound}
      draft={activeId ? undefined : { agentId: space.personal && pickedAgent?.ownerId !== user?.id ? undefined : pickedAgent?.id,
        persist: persistOutboundDraft, onSaved: () => openMaterialized(true) }}
      agentHref={activeId && outboundAgentId ? space.href(`/agents/${encodeURIComponent(outboundAgentId)}?settings=outbound`) : undefined} />}
  </AssistantRuntimeProvider>
}

function readStorage(storage: Storage, key: string): string {
  try { return storage.getItem(key) ?? '' } catch { return '' }
}
function writeStorage(storage: Storage, key: string, value: string) {
  try { if (value) storage.setItem(key, value); else storage.removeItem(key) } catch {}
}

function readBriefDraft(key: string): DraftBrief[] {
  try {
    const values = JSON.parse(readStorage(sessionStorage, key)) as DraftBrief[]
    if (!Array.isArray(values)) return []
    return values.filter((one) => one && typeof one.id === 'string' && typeof one.title === 'string' &&
      Number.isSafeInteger(one.version)).slice(0, MAX_BRIEFS_PER_MESSAGE)
  } catch { return [] }
}

function writeBriefDraft(key: string, briefs: DraftBrief[]) {
  writeStorage(sessionStorage, key, briefs.length ? JSON.stringify(briefs.map(({ id, title, version }) => ({ id, title, version }))) : '')
}

function readStagedPresets(key: string): StagedPreset[] {
  try {
    const values = JSON.parse(readStorage(sessionStorage, key)) as StagedPreset[]
    return Array.isArray(values) ? values.filter((one) => one && typeof one.key === 'string' && typeof one.title === 'string' &&
      (one.action === 'install' || one.action === 'drop') && (one.kind === 'playbook' || one.kind === 'guideline')) : []
  } catch { return [] }
}
