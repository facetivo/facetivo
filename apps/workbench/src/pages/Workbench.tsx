import { useEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useParams, useLocation } from 'react-router-dom'
import { Avatar, Button, IconButton, Menu, Modal, Spinner } from '@console/components/ui'
import {
  CheckIcon,
  ChevronDownIcon,
  ChevronLeftIcon,
  ChevronRightIcon,
  ChevronUpIcon,
  LogOutIcon,
  NotePenIcon,
  PanelRightIcon,
  PlusIcon,
  KeyIcon,
  RobotIcon,
  SendIcon,
  StopIcon,
  TrashIcon,
  WorkbenchIcon,
} from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { localizedList, localizedText } from '@console/lib/text'
import { ApiError, api } from '@console/lib/api'
import { skipQuestion, streamReply, type StreamEvent } from '../stream'
import CompactionSeam from '../components/CompactionSeam'
import ToolCall from '../components/ToolCall'
import ToolTimeline from '../components/ToolTimeline'
import ContextRing from '../components/ContextRing'
import MemoryMenu from '../components/MemoryMenu'
import { usePresets, type CommandResult } from '../components/presets/usePresets'
import { PresetCommands } from '../components/presets/PresetCommands'
import PresetsPanel from '../components/presets/PresetsPanel'
import PresetEditor from '../components/presets/PresetEditor'
import ScratchpadDialog from '../components/ScratchpadDialog'
import Markdown from '../components/Markdown'
import Thinking from '../components/Thinking'
import MessageActions from '../components/MessageActions'
import AgentsPanel from '../components/agents/AgentsPanel'
import AgentEditor from '../components/agents/AgentEditor'
import ArtifactsPanel, { type ArtifactTab } from '../components/artifacts/ArtifactsPanel'
import PagePicker from '../components/artifacts/PagePicker'
import DocumentsPanel from '../components/documents/DocumentsPanel'
import DocumentEditor from '../components/documents/DocumentEditor'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'
import { useTheme, type ThemeChoice } from '@console/state/theme'
import type {
  ChatMessage,
  Conversation,
  DocumentFormat,
  DocumentNode,
  PendingQuestion,
  ProviderModel,
  ReasoningEffort,
} from '@console/types'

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

/**
 * The transcript as a reader should see it.
 *
 * Two things a record and a reading disagree about. A summary is written when it is written —
 * which, inside a turn, is after the rows it stands in for — so it is placed where its cut is
 * rather than where its row is; and only the newest one is shown, because each compaction
 * covers everything the one before it did. A step that only called a tool leaves an empty
 * assistant row behind; the tool block below it is the readable half of the same event.
 */
const forDisplay = (messages: ChatMessage[]) => {
  const summaries = messages.filter((message) => message.replacesThrough)
  const newest = summaries.reduce<ChatMessage | null>(
    (last, message) => (!last || message.seq > last.seq ? message : last),
    null,
  )
  const kept = messages.filter((message) => {
    if (message.replacesThrough) return message === newest
    if (message.role === 'assistant' && !message.content.trim() && !message.reasoning?.trim()) {
      return false
    }
    return true
  })
  if (!newest) return kept
  // Placed by the seq it replaces, so the seam sits where the cut was made.
  return [...kept].sort((a, b) => {
    const position = (message: ChatMessage) =>
      message.replacesThrough ? message.replacesThrough + 0.5 : message.seq
    return position(a) - position(b)
  })
}


/**
 * A turn as the pieces it is drawn in: a message, or a step — the working-out that led to a tool
 * call, and the calls themselves.
 *
 * A step is one piece rather than two because it is one event: a row that says nothing but what it
 * thought, followed by the tools it thought about, reads as a heading over its own body. Drawn as
 * two rows it is a label, a gap, and then the thing the label was about.
 *
 * Consecutive results become one piece because they are one step's work — a model that reached for
 * two tools at once did one thing, and drawing it as two rows says it did two.
 */
/**
 * A turn as the pieces it is drawn in: a message, or the run of tool results one step left
 * behind. Consecutive results become one piece because they are one step's work — a model that
 * reached for two tools at once did one thing, and drawing it as two rows says it did two.
 *
 * A step's working-out is a message of its own. It is not part of the call it led to: it is what
 * the model thought, and the call is what it did about it.
 */
const segmentsOf = (pair: ChatMessage[]): (ChatMessage | ChatMessage[])[] => {
  const pieces: (ChatMessage | ChatMessage[])[] = []
  for (const message of pair) {
    const last = pieces[pieces.length - 1]
    if (message.role !== 'tool') {
      pieces.push(message)
      continue
    }
    if (Array.isArray(last)) last.push(message)
    else pieces.push([message])
  }
  return pieces
}

/**
 * The sentence a turn ends on — the one the reader is answering back to.
 *
 * A step that said something and then went on to call a tool is part of that turn, not its end:
 * it carries no rating row, because a rating row under a sentence nobody has finished reading is
 * a row in the middle of a paragraph, and its reserved height reads as a blank line.
 */
const replyOf = (pair: ChatMessage[]) =>
  [...pair].reverse().find((message) => message.role === 'assistant')

// A message the user has sent but the server has not echoed back yet. Its id is not a uuid on
// purpose: nothing may confuse it for a row that exists.
let optimisticCount = 0
function optimisticUser(
  conversationId: string,
  content: string,
  choice: ModelChoice | null,
): ChatMessage {
  optimisticCount += 1
  return {
    id: `pending-${optimisticCount}`,
    conversationId,
    role: 'user',
    seq: Number.MAX_SAFE_INTEGER,
    content,
    status: 'complete',
    provider: choice?.providerName ?? '',
    modelId: choice?.model?.id ?? '',
    reasoningEffort: choice?.model?.reasoningEfforts[0] ?? '',
    contextWindow: 0,
    usage: { promptTokens: 0, completionTokens: 0, cachedTokens: 0, cacheWriteTokens: 0 },
    feedback: 0,
    version: 0,
    createdAt: new Date().toISOString(),
  }
}

export function WorkbenchPage() {
  const { t, errorText, locale, setLocale } = useI18n()
  const { can, user, logout } = useAuth()
  const { choice: themeChoice, setChoice: setThemeChoice } = useTheme()
  const { push } = useToast()
  const queryClient = useQueryClient()

  // The conversation in the address is the conversation on screen. Nothing keeps a second
  // copy of that fact: reload, Back and a pasted link all land on the same thread because the
  // URL is the only place the choice is written down.
  const { conversationId: routedId, agentId: routedAgentId, slug: routedSlug } = useParams()
  const location = useLocation()
  const navigate = useNavigate()
  // The agents workspace is a mode of this page rather than a second app: the rail, the account
  // menu and the sidebar are the same furniture, and switching between chatting and editing an
  // agent is one navigation away.
  const agentsMode = location.pathname === '/agents' || location.pathname.startsWith('/agents/')
  const creatingAgent = location.pathname === '/agents/new'
  // Pages are the third mode of the same page: the rail, the account menu and the sidebar do not
  // change when somebody moves from a thread to a document.
  const docsMode = location.pathname === '/doc' || location.pathname.startsWith('/doc/')
  // A preset is edited where the list points at, like an agent: `/presets/:key`. Creating has no
  // address of its own — it is a blank form, and a blank form is not something to link to.
  const presetsMode =
    location.pathname === '/presets' || location.pathname.startsWith('/presets/')
  const routedPresetKey = location.pathname.startsWith('/presets/')
    ? decodeURIComponent(location.pathname.slice('/presets/'.length))
    : null
  const activeId = routedId ?? null

  // What may be installed into this thread's context, and the one line that changes it.
  const presets = usePresets(activeId)

  // The presets page reads the same query the composer does, so writing one makes it installable
  // without a reload.
  const presetsQuery = useQuery({
    queryKey: ['presets'],
    queryFn: () => api.listPresets(),
    enabled: presetsMode,
  })
  // Where a new preset may be written: the reader's groups. Their own space is the page's own word,
  // so it is not in this list.
  const spacesQuery = useQuery({
    queryKey: ['presets', 'spaces'],
    queryFn: () => api.presetSpaces(),
    enabled: presetsMode,
    staleTime: 60_000,
  })
  const [creatingPreset, setCreatingPreset] = useState(false)
  const editingPreset = routedPresetKey
    ? ((presetsQuery.data?.items ?? []).find((one) => one.key === routedPresetKey) ?? null)
    : null

  // The list is the page: landing on it with nothing chosen would draw an empty panel beside an
  // empty column, so the first preset opens itself. Creating is the one reason to arrive elsewhere.
  useEffect(() => {
    if (!presetsMode || routedPresetKey || creatingPreset) return
    const first = presetsQuery.data?.items?.[0]
    if (first) navigate(`/presets/${encodeURIComponent(first.key)}`, { replace: true })
  }, [presetsMode, routedPresetKey, creatingPreset, presetsQuery.data, navigate])
  const setActiveId = (id: string | null) => navigate(id ? `/c/${id}` : '/')
  const [agentDirty, setAgentDirty] = useState(false)
  // What a dirty editor is waiting to do instead of losing its changes: open another agent, start
  // a new one, or go back to chatting. It is a route rather than a callback so the dialog can say
  // where it is going.
  const [pendingAgent, setPendingAgent] = useState<string | 'new' | 'chat' | null>(null)
  const agentsQuery = useQuery({
    queryKey: ['agents'],
    queryFn: api.listAgents,
    enabled: agentsMode,
  })

  // The tabs beside a conversation, remembered across reloads: what somebody was working on does not
  // disappear because the tab was refreshed, and neither does the column they opened it in.
  const [tabs, setTabs] = useState<OpenTab[]>(() => restoreArtifacts().tabs)
  const [activeTab, setActiveTab] = useState<string | null>(() => restoreArtifacts().active)
  const [artifactsOpen, setArtifactsOpen] = useState(() => restoreArtifacts().tabs.length > 0)
  const [artifactsExpanded, setArtifactsExpanded] = useState(false)
  const [artifactsWidth, setArtifactsWidth] = useState(480)
  const openTab = tabs.find((tab) => tab.id === activeTab) ?? tabs[0] ?? null

  useEffect(() => {
    rememberArtifacts(tabs, activeTab)
  }, [tabs, activeTab])

  // Opening a page is opening a tab: the one it is already in, the empty one if there is one, and a
  // new one after that. A page never opens twice side by side — the strip is what is open, not a
  // history of what was looked at.
  const openArtifact = (slug: string) => {
    setArtifactsOpen(true)
    // A page a run just created is not in the list yet, and a tab with a slug where its name
    // belongs is a tab nobody can pick out of a strip.
    void queryClient.invalidateQueries({ queryKey: ['documents'] })
    const existing = tabs.find((tab) => tab.slug === slug)
    if (existing) {
      setActiveTab(existing.id)
      return
    }
    const blank = tabs.find((tab) => tab.slug === null)
    if (blank) {
      setTabs(tabs.map((tab) => (tab.id === blank.id ? { ...tab, slug } : tab)))
      setActiveTab(blank.id)
      return
    }
    const id = `tab-${Date.now()}`
    setTabs([...tabs, { id, slug }])
    setActiveTab(id)
  }
  const newTab = () => {
    const id = `tab-${Date.now()}`
    setTabs([...tabs, { id, slug: null }])
    setActiveTab(id)
    setArtifactsOpen(true)
  }
  const closeTab = (id: string) => {
    const rest = tabs.filter((tab) => tab.id !== id)
    setTabs(rest)
    if (activeTab === id) setActiveTab(rest.at(-1)?.id ?? null)
    // Nothing left to show: the column was the tabs.
    if (rest.length === 0) {
      setArtifactsOpen(false)
      setArtifactsExpanded(false)
    }
  }
  const closeArtifacts = () => {
    setArtifactsOpen(false)
    setArtifactsExpanded(false)
  }

  // Pages are fetched when the tree is on screen or when the column can open one.
  const documentsQuery = useQuery({
    queryKey: ['documents'],
    queryFn: api.listDocuments,
    // The column can open a page too, and a tab strip is unreadable without the titles.
    enabled: docsMode || artifactsOpen,
  })
  // The tree is one section per group, so it needs the names of the groups the reader is in.
  const groupsQuery = useQuery({
    queryKey: ['groups', 'mine'],
    queryFn: () => api.listGroups({ pageSize: 100 }),
    enabled: docsMode,
  })
  const openDocument = (slug: string) => navigate(`/doc/${encodeURIComponent(slug)}`)
  // A page is created before it is named. The name is typed in the editor, so the tree never
  // interrupts anybody with a dialog asking what to call it.
  // A drop: the tree is redrawn from the answer rather than patched, because a move renumbers the
  // siblings it left and the ones it joined, and guessing that locally is how a tree drifts.
  const moveDocument = async (slug: string, parentId: string | null, beforeId: string | null) => {
    await api.moveDocument(slug, { parentId, beforeId })
    void queryClient.invalidateQueries({ queryKey: ['documents'] })
  }
  // The other kind of move: another home, which is another answer to who may read it. An empty
  // group is the person's own tree, which is how the endpoint spells "take it back out".
  const moveDocumentHome = async (slug: string, groupId: string | null) => {
    await api.moveDocument(slug, { groupId: groupId ?? '', parentId: null, beforeId: null })
    void queryClient.invalidateQueries({ queryKey: ['documents'] })
  }
  const createDocument = async (
    parentId: string | null,
    format: DocumentFormat,
    groupId: string | null,
  ) => {
    const { document: created } = await api.createDocument({ title: '', parentId, format, groupId })
    void queryClient.invalidateQueries({ queryKey: ['documents'] })
    openDocument(created.slug)
  }
  // Deleting belongs to the tree, so this has to answer the question the tree cannot: where the
  // page in front of the reader goes when the page itself is gone.
  const deleteDocument = async (node: DocumentNode) => {
    await api.deleteDocument(node.slug, node.version)
    void queryClient.invalidateQueries({ queryKey: ['documents'] })
    if (node.slug === routedSlug) navigate('/doc')
  }
  const [draft, setDraft] = useState('')
  const [scratchOpen, setScratchOpen] = useState(false)
  const [scratchScope, setScratchScope] = useState<'memory' | 'note'>('memory')
  const [titleDraft, setTitleDraft] = useState('')
  // The turn that is running, one entry per model call. A model that calls a tool twice says two
  // things in two steps, and gluing them into one string makes a paragraph nobody wrote — the same
  // mistake the working-out had.
  const [liveSteps, setLiveSteps] = useState<{ reasoning: string; text: string }[]>([
    { reasoning: '', text: '' },
  ])
  // The model's working-out, kept apart from the answer: it is not what it said.
  const live = liveSteps[liveSteps.length - 1]
  const streaming = live.text
  const reasoning = live.reasoning
  const [reasoningSeconds, setReasoningSeconds] = useState(0)
  // The turn has said nothing for long enough that the reader should stop waiting quietly. It is
  // not the same as a dead connection — a keep-alive resets this — but a stream that produces
  // neither is the case worth naming.
  const [stalled, setStalled] = useState(false)
  const [sending, setSending] = useState(false)
  // A compaction is running: the turn is spending a model call on replacing its own older
  // half, and nothing has been asked of the model yet.
  const [compacting, setCompacting] = useState(false)
  const [stopping, setStopping] = useState(false)
  // A phone starts with the drawer shut: the thread is the page, and a 360px panel beside it
  // would leave a column narrower than a message.
  const [navCollapsed, setNavCollapsed] = useState(() => window.innerWidth < 768)

  // The dirty flag belongs to the editor, which unmounts when the URL leaves it — including by
  // the browser's Back button, which no click handler on this page sees. Clearing it here keeps
  // the next agent from being guarded by changes that are no longer on screen.
  useEffect(() => {
    if (agentsMode && (routedAgentId || creatingAgent)) return
    setAgentDirty(false)
  }, [agentsMode, routedAgentId, creatingAgent])
  const [composerHeight, setComposerHeight] = useState<number | null>(null)
  // A new chat is a blank page that owns no row yet: the model is picked before the
  // first message and only then does the conversation exist, the way LibreChat's
  // `/c/new` behaves.
  const [draftModel, setDraftModel] = useState<ModelChoice | null>(null)
  const [draftContext, setDraftContext] = useState(0)
  const [draftEffort, setDraftEffort] = useState<ReasoningEffort>('')
  const [pickerOpen, setPickerOpen] = useState(false)
  // The user's own message, shown the moment they send it rather than when the reply starts.
  // A greyed-in bubble that is still "sending" is the difference between "it went" and a
  // screen that sits on "Thinking…" for however long the model takes to say its first word.
  const [pendingUser, setPendingUser] = useState<ChatMessage | null>(null)
  const pendingUserRef = useRef<ChatMessage | null>(null)
  // Closing the question panel is local to the reader: the turn stays parked on the
  // server, so hiding the panel only changes what this page draws. It is remembered by
  // question id, which reopens the panel by itself when a different question arrives.
  const [hiddenQuestion, setHiddenQuestion] = useState<string | null>(null)
  const scrollRef = useRef<HTMLDivElement>(null)
  // Whether the transcript is pinned to its newest line. A reader at the bottom is reading what is
  // arriving and should be carried along with it; a reader who has scrolled up is reading something
  // else, and moving their page out from under them is the one thing an arriving reply must not do.
  const atBottom = useRef(true)
  const composerRef = useRef<HTMLTextAreaElement>(null)
  const composerBoxRef = useRef<HTMLDivElement>(null)
  const abortRef = useRef<AbortController | null>(null)
  // Whether the input method is mid-composition. A ref, not state: it is read in a key
  // handler and never belongs in a render.
  const composingRef = useRef(false)
  const compositionEndedAt = useRef(0)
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

  // The history is read a page at a time: a reader with two hundred threads should not wait
  // for all of them to paint a sidebar they will scroll four screens of.
  const conversations = useInfiniteQuery({
    queryKey: ['conversations'],
    queryFn: ({ pageParam }) => api.listConversations({ cursor: pageParam || undefined }),
    initialPageParam: '',
    getNextPageParam: (last) => last.nextCursor || undefined,
  })
  const threads = conversations.data?.pages.flatMap((page) => page.items) ?? []
  const providers = useQuery({
    queryKey: ['providers'],
    queryFn: () => api.listProviders({ pageSize: 100 }),
  })

  const messages = useQuery({
    queryKey: ['conversation', activeId],
    queryFn: () => api.listMessages(activeId!),
    enabled: Boolean(activeId),
  })

  // A stale link is not an error page: it is a conversation that used to exist. Only a 404
  // sends the reader back — a network hiccup is the reader's problem to retry, not a reason to
  // throw away where they were.
  useEffect(() => {
    if (!activeId || !messages.isError) return
    const failure = messages.error
    if (!(failure instanceof ApiError) || failure.status !== 404) return
    push('error', t('workbench.thinking'), errorText(failure))
    navigate('/', { replace: true })
  }, [activeId, messages.isError, messages.error, navigate, push, t, errorText])

  const listed = useMemo(
    () => threads.find((item) => item.id === activeId) ?? null,
    [threads, activeId],
  )
  // A link can point at a thread the first page does not carry: the list is paged, so the
  // header would otherwise have no title to show for a conversation that clearly exists.
  const linked = useQuery({
    queryKey: ['conversation-meta', activeId],
    queryFn: () => api.getConversation(activeId!),
    enabled: Boolean(activeId) && !listed && !conversations.isPending,
  })
  const active = listed ?? linked.data?.conversation ?? null
  // The starters are a language map copied from the agent, with the agent's default locale copied
  // beside it. Never a machine translation at render time.
  const activeStarters = localizedList(
    active?.starters,
    active?.agentDefaultLocale ?? 'en',
    locale,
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
    // The first page starts with the thread touched most recently — that is the one whose
    // model a new chat should inherit.
    const last = threads[0]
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

  // The transcript follows the reply while the reply is being written, and only while the reader is
  // at the bottom of it. Keyed on `liveSteps` rather than on the answer's text because a step can
  // spend a minute thinking before it says anything: the height grows on the working-out too, and a
  // reader left behind by it is watching a frozen screen with a caret somewhere below the fold.
  useEffect(() => {
    const node = scrollRef.current
    if (!node || !atBottom.current) return
    node.scrollTop = node.scrollHeight
  }, [messages.data, liveSteps])

  // Another conversation opens at its own end, whatever the last one was being read at.
  useEffect(() => {
    atBottom.current = true
  }, [activeId])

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
    setLiveSteps([{ reasoning: '', text: '' }])
    setDraftModel(current && current.model ? current : choices[0] ?? null)
    setDraftContext(current?.model?.contextWindows.at(-1)?.value ?? 0)
    setDraftEffort(current?.model?.reasoningEfforts[0] ?? '')
    requestAnimationFrame(() => composerRef.current?.focus())
  }

  // The agent editor is a document, so leaving it has to be a decision when it has unsaved
  // changes. Every way out goes through here: the agent list, the new-agent button, the rail, and
  // the dialog that asks what to do.
  const openAgent = (id: string) => {
    if (id === routedAgentId) return
    if (agentDirty) {
      setPendingAgent(id)
      return
    }
    navigate(`/agents/${id}`)
    // A phone shows the list as a drawer over the page: choosing an agent means being done with
    // the list, the same rule the conversation panel follows.
    if (window.innerWidth < 768) setNavCollapsed(true)
  }

  const openNewAgent = () => {
    if (creatingAgent) return
    if (agentDirty) {
      setPendingAgent('new')
      return
    }
    navigate('/agents/new')
    if (window.innerWidth < 768) setNavCollapsed(true)
  }

  // The rail's agents button is a workspace, like the chat one: from the chat it opens the
  // agents list, and inside the agents workspace it only brings the list back on a phone. It is
  // not a second Back button, because the editor's own back arrow is that.
  const openAgentList = () => {
    setNavCollapsed(false)
    if (!agentsMode) navigate('/agents')
  }

  // A run that wrote a page hands it to the column. Only writes: a read is a question the run asked
  // itself, and opening the page it read would move what somebody is looking at for no reason.
  const lastCall = useRef<{ conversation: string | null; id: string | null }>({
    conversation: null,
    id: null,
  })
  // What the strip calls each tab: the page's title, or the last thing known about it while the
  // list is loading. A slug is not a name.
  const titles = new Map((documentsQuery.data?.items ?? []).map((page) => [page.slug, page.title]))
  const strip: ArtifactTab[] = tabs.map((tab) => ({
    id: tab.id,
    label: tab.slug ? (titles.get(tab.slug) ?? tab.slug) : null,
  }))

  const said = messages.data?.items
  useEffect(() => {
    if (!activeId) return
    const last = said?.length
      ? [...said].reverse().find((item) => item.call?.name?.startsWith('document_'))
      : undefined
    const seen = lastCall.current
    if (seen.conversation !== activeId) {
      // Opening a conversation is not a run: whatever it already did is history. What it has not
      // done yet is a call this effect never saw, which is why a conversation with no calls still
      // has to be recorded — otherwise its first call is mistaken for history and never opens.
      lastCall.current = { conversation: activeId, id: last?.id ?? null }
      return
    }
    if (!last || seen.id === last.id) return
    lastCall.current = { conversation: activeId, id: last.id }
    if (!last.call || !WRITES.has(last.call.name)) return
    const slug = writtenPage(last.content)
    if (slug) openArtifact(slug)
  }, [activeId, said])

  const openChatWorkspace = () => {
    if (agentsMode && agentDirty) {
      setPendingAgent('chat')
      return
    }
    newChat()
  }

  const resolvePending = (discard: boolean) => {
    const target = pendingAgent
    setPendingAgent(null)
    if (!discard || target === null) return
    setAgentDirty(false)
    if (target === 'chat') {
      newChat()
      return
    }
    if (target === 'new') navigate('/agents/new')
    else navigate(`/agents/${target}`)
    if (window.innerWidth < 768) setNavCollapsed(true)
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

  // How long a turn may produce nothing before the reader is told it is not producing anything.
  // The server's own guard on a silent upstream is shorter; this is what covers a connection that
  // died without a word.
  const STALL_MS = 150_000

  // Every way a turn can run — a message, an answer, a skip — streams the same way and
  // ends the same way. Only the call that starts the run differs, so the reader's side
  // of it (deltas, parked, failures, refetch on either) lives here once.
  const drive = async (
    conversationId: string,
    run: (onEvent: (event: StreamEvent) => void, signal: AbortSignal) => Promise<void>,
  ) => {
    // Sending is the reader asking for what comes next, so it wins over having scrolled up: the
    // answer they asked for is the one thing they are waiting to see.
    atBottom.current = true
    setLiveSteps([{ reasoning: '', text: '' }])
    setReasoningSeconds(0)
    setCompacting(false)
    setSending(true)
    setStalled(false)
    const controller = new AbortController()
    abortRef.current = controller
    // Anything at all — a delta, a heartbeat — is the turn being alive. The server gives up on a
    // silent upstream after two minutes; this only has to outlast that, as the last resort for a
    // connection that died without saying so.
    let quiet = window.setTimeout(() => setStalled(true), STALL_MS)
    const alive = () => {
      window.clearTimeout(quiet)
      quiet = window.setTimeout(() => setStalled(true), STALL_MS)
    }
    try {
      await run((event) => {
        alive()
        if (event.event === 'delta' || event.event === 'reasoning') {
          const field = event.event === 'delta' ? 'text' : 'reasoning'
          setLiveSteps((steps) => {
            const next = steps.slice()
            const last = next[next.length - 1]
            next[next.length - 1] = { ...last, [field]: last[field] + event.text }
            return next
          })
        }
        // A new model call: whatever the last one said is finished, and the next starts empty.
        if (event.event === 'step') {
          setLiveSteps((steps) => {
            const last = steps[steps.length - 1]
            if (!last.reasoning && !last.text) return steps
            return [...steps, { reasoning: '', text: '' }]
          })
          setReasoningSeconds(0)
        }
        // The summary is put in the transcript the moment it is written rather than with the
        // next refetch: a compaction that happens between two tool calls would otherwise show
        // up after the answer it made room for.
        if (event.event === 'compacting') setCompacting(true)
        if (event.event === 'compacted') {
          setCompacting(false)
          // A compaction that gave up says so with a null summary: the label goes, and the
          // conversation is left as long as it was.
          const summary = event.message
          if (summary) {
            queryClient.setQueryData<{ items: ChatMessage[]; pending: PendingQuestion | null }>(
              ['conversation', conversationId],
              (current) =>
                current ? { ...current, items: [...current.items, summary] } : current,
            )
          }
        }
        if (event.event === 'error' && event.code !== 'user_cancelled') {
          push('error', t('workbench.turnFailed'), event.message)
          // A turn can fail after it has done work — a budget spent, an upstream refusal at the
          // fourth step — and what it did is in the transcript whether or not the stream reached
          // its end. Without this the rows only appear on the next reload, which reads as loss.
          queryClient.invalidateQueries({ queryKey: ['conversation', conversationId] })
        }
        if (event.event === 'awaiting' || event.event === 'done') {
          // The rows that are about to arrive carry the same words; keeping both for a frame
          // would flash two blocks where there is one.
          setLiveSteps([{ reasoning: '', text: '' }])
          queryClient.invalidateQueries({ queryKey: ['conversation', conversationId] })
          queryClient.invalidateQueries({ queryKey: ['conversations'] })
        }
      }, controller.signal)
    } catch (err) {
      // A stop is not a failure: the server already stored what it had, so the
      // transcript is what the reader should see next.
      if (!controller.signal.aborted) {
        push('error', t('workbench.thinking'), errorText(err))
      }
    } finally {
      window.clearTimeout(quiet)
      setStalled(false)
      abortRef.current = null
      setSending(false)
      setStopping(false)
      setLiveSteps([{ reasoning: '', text: '' }])
      setCompacting(false)
      // Aborting leaves the local text unverified; an interrupted turn is stored as
      // `partial`, and only a refetch shows what that turned out to be.
      const shown = pendingUserRef.current
      await queryClient.invalidateQueries({ queryKey: ['conversation', conversationId] })
      queryClient.invalidateQueries({ queryKey: ['conversations'] })
      // The stored transcript is the truth now. Only the optimistic message this turn put
      // there is dropped — a second send may already have put its own in place.
      setPendingUser((current) => (current && current === shown ? null : current))
      if (pendingUserRef.current === shown) pendingUserRef.current = null
    }
  }

  // The badge counts while the model is working and nothing else is happening. There is no
  // field for "seconds so far" — the row only settles with a duration once it is done — so
  // the number is the reader's side of it.
  const thinkingActive = sending && streaming === '' && reasoning !== ''

  useEffect(() => {
    if (!thinkingActive) return
    const id = setInterval(() => setReasoningSeconds((value) => value + 1), 1000)
    return () => clearInterval(id)
  }, [thinkingActive])

  // Answering a question answers it: the panel must go the moment the reader commits, not when
  // the run that follows finishes. Waiting means the question sits under the reply that is
  // already answering it, which reads as the answer arriving before the question.
  const clearQuestion = (conversationId: string) => {
    queryClient.setQueryData<{ items: ChatMessage[]; pending: PendingQuestion | null }>(
      ['conversation', conversationId],
      (current) => (current ? { ...current, pending: null } : current),
    )
  }

  const presetNotice = (answer: CommandResult): [string, string] => {
    switch (answer.message) {
      case 'installed':
        return [t('workbench.presetInstalled'), answer.title]
      case 'dropped':
        return [t('workbench.presetDropped'), answer.title]
      case 'unknown':
        return [t('workbench.presetUnknown'), answer.key]
      case 'noConversation':
        return [t('workbench.presetNoConversation'), '']
      case 'deferred':
        return [t('workbench.presetDeferred'), answer.title]
      default:
        return [t('workbench.presetFailed'), answer.title]
    }
  }

  // A line that is a command is answered here and never becomes a message: `/key` installs a preset
  // into this thread's context, `/-key` takes it back.
  const runCommand = async (line: string): Promise<boolean> => {
    const answer = await presets.run(line)
    if (!answer) return false
    setDraft('')
    // A preset named before there is a thread is remembered rather than refused: the send below is
    // what creates the thread, and that is the moment it can be installed into.
    if (answer.message === 'deferred') {
      setPendingPresets((staged) => [...staged, { action: answer.action, key: answer.key, title: answer.title }])
    }
    const [title, detail] = presetNotice(answer)
    push(answer.ok ? 'success' : 'error', title, detail)
    return true
  }

  // The composer's chip for an installed preset. Same command as `/-key`, without touching what the
  // person is in the middle of typing.
  const dropInstalled = async (key: string) => {
    // A click is not a line waiting to be sent: the reader pointed at a chip and asked for it to go.
    try {
      await presets.apply('drop', key)
    } catch (err) {
      push('error', t('workbench.presetFailed'), `${key}: ${errorText(err)}`)
    }
  }

  // Lines staged in the composer: `/key` and `/-key` are not run when typed, only when the message
  // they belong to is sent. They are on screen as chips, because a staged line the reader cannot see
  // is a line they will run by accident.
  const [pendingPresets, setPendingPresets] = useState<
    { action: 'install' | 'drop'; key: string; title: string }[]
  >([])

  const send = async (override?: string) => {
    const content = (override ?? draft).trim()
    if (!content || sending) return
    // An override is a resend of something already said, so it is never read as a command.
    if (override === undefined && (await runCommand(content))) return
    if (!activeId && !current?.model) {
      push('error', t('workbench.noModels'), t('workbench.noModels'))
      return
    }
    // Answering a question is not a new user turn: that message becomes the question's result,
    // and a second bubble would say it twice.
    const answering = Boolean(messages.data?.pending)
    setDraft('')
    let conversationId: string
    try {
      conversationId = await conversationForSend()
    } catch (err) {
      // Nothing was sent, so the text goes back where it was: retyping a message because a
      // request failed is the reader paying for something that is not their fault.
      setDraft(content)
      push('error', t('workbench.thinking'), errorText(err))
      return
    }
    // The thread exists now, so what was named before it did can be installed into it. A failure
    // here is not worth stopping the message for: the preset is a note about how to work, and the
    // question is already worth answering.
    if (pendingPresets.length > 0) {
      const staged = [...pendingPresets]
      setPendingPresets([])
      for (const one of staged) {
        try {
          if (one.action === 'drop') await api.dropPreset(conversationId, one.key)
          else await api.installPreset(conversationId, one.key)
        } catch (err) {
          // Said out loud: a preset that was named and then silently absent is a rule the reader
          // believes is in force.
          push('error', t('workbench.presetFailed'), `${one.title}: ${errorText(err)}`)
        }
      }
      void queryClient.invalidateQueries({ queryKey: ['presets', 'installed', conversationId] })
    }
    clearQuestion(conversationId)
    if (!answering) {
      const optimistic = optimisticUser(conversationId, content, current)
      pendingUserRef.current = optimistic
      setPendingUser(optimistic)
    }
    await drive(conversationId, (onEvent, signal) =>
      streamReply(conversationId, content, onEvent, signal),
    )
  }

  // Skipping is an answer with nothing in it: the model keeps going without the value it
  // asked for, which is the whole point of offering it next to Confirm.
  const skip = async () => {
    if (!activeId || sending) return
    const conversationId = activeId
    clearQuestion(conversationId)
    await drive(conversationId, (onEvent, signal) =>
      skipQuestion(conversationId, onEvent, signal),
    )
  }

  // A rating is one click and nothing else happens, so it lands in the cache first and is
  // corrected by the refetch: waiting on a round trip would make the button feel broken.
  const rate = (messageID: string, rating: number) => {
    if (!activeId) return
    const conversationId = activeId
    queryClient.setQueryData<{ items: ChatMessage[]; pending: PendingQuestion | null }>(
      ['conversation', conversationId],
      (current) =>
        current
          ? {
              ...current,
              items: current.items.map((item) =>
                item.id === messageID ? { ...item, feedback: rating } : item,
              ),
            }
          : current,
    )
    api.rateMessage(messageID, rating).then(
      () => queryClient.invalidateQueries({ queryKey: ['conversation', conversationId] }),
      (err) => {
        push('error', t('workbench.rateUp'), errorText(err))
        queryClient.invalidateQueries({ queryKey: ['conversation', conversationId] })
      },
    )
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

  const items = threads
  // What is drawn is `forDisplay`'s decision and nobody else's: it drops a step that left nothing
  // behind, and keeps one that left only its working-out. Filtering here as well dropped the
  // thinking of every step that called a tool — the row looks empty until you look for the other
  // channel.
  const transcript = messages.data?.items ?? []
  // The reader's own message goes in before the server has echoed it. Waiting for the reply
  // to start before showing what was asked spends the whole turn looking at "Thinking…".
  //
  // Unless the transcript already has it: a new conversation's first fetch can land after the
  // row was stored, and then both copies would be on screen.
  //
  // And only in the conversation it belongs to: switching threads mid-answer must not carry
  // the message into another one.
  const shown = (() => {
    if (!pendingUser || pendingUser.conversationId !== activeId) return forDisplay(transcript)
    const lastUser = [...transcript].reverse().find((message) => message.role === 'user')
    if (lastUser?.content === pendingUser.content) return forDisplay(transcript)
    return [...forDisplay(transcript), pendingUser]
  })()
  // A turn is the message sent plus everything said back to it. Grouping here is what lets
  // the gap inside a turn be smaller than the gap between turns — the only thing that makes
  // the transcript read as question/answer rather than as a list of rows.
  const pairs: ChatMessage[][] = []
  for (const message of shown) {
    // A summary closes the turn it stands behind rather than opening a new one: it belongs to
    // the messages it replaced, not to the question that follows.
    const startsTurn = message.role === 'user' && !message.replacesThrough
    if (startsTurn || pairs.length === 0) pairs.push([])
    pairs[pairs.length - 1].push(message)
  }
  // The newest reply keeps its actions on screen; older ones reveal them on hover.
  const latestReply = [...transcript].reverse().find((message) => message.role === 'assistant')?.id

  const pending = messages.data?.pending ?? null
  // Whether the turn is over is the server's answer, not the client's guess: `turn` is `idle` only
  // when nothing is being written and nothing is waiting on a person. `sending` covers the one
  // window the server cannot see from here — a request that has left this tab but has not opened a
  // row yet — and nothing else.
  const turnInFlight = sending || (messages.data?.turn ?? 'idle') !== 'idle'
  const composerReady = Boolean(current?.model)

  // `/` opens the list; `/att` narrows it. A space ends the command, because that is where the line
  // stops being a command and starts being a message about one.
  const commandPrefix =
    draft.startsWith('/') && !draft.includes(' ') && draft.length > 0 ? draft.slice(1) : null
  const commandItems = commandPrefix === null
    ? []
    : presets.available.filter((one) => one.key.startsWith(commandPrefix))
  const [commandIndex, setCommandIndex] = useState(0)
  useEffect(() => {
    setCommandIndex(0)
  }, [commandPrefix])

  // A textarea does not grow with its text on its own: past `rows` it scrolls, which leaves the
  // line being typed below the fold and asks the reader to scroll a box they are already in.
  // So the height is set from the content each time it changes, up to a ceiling — past that the
  // box would eat the conversation.
  useEffect(() => {
    const node = composerRef.current
    if (!node) return
    node.style.height = 'auto'
    const ceiling = Math.round(window.innerHeight * 0.4)
    node.style.height = `${Math.min(node.scrollHeight, ceiling)}px`
    // Measuring means resetting the height first, which also resets the scroll: past the ceiling
    // the box would jump back to its first line on every keystroke, putting the one being typed
    // out of sight. What is being written is at the end, so the view goes there.
    if (node.scrollHeight > node.clientHeight) node.scrollTop = node.scrollHeight
  }, [draft])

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
          // Enter that is finishing a composition belongs to the input method, not to the
          // form: it picks a candidate. Sending on it would turn "你好" into "nihao" sent.
          onCompositionStart={() => {
            composingRef.current = true
          }}
          onCompositionEnd={() => {
            composingRef.current = false
            compositionEndedAt.current = Date.now()
          }}
          onKeyDown={(event) => {
            if (commandItems.length > 0) {
              const at = Math.min(commandIndex, commandItems.length - 1)
              if (event.key === 'ArrowDown') {
                event.preventDefault()
                setCommandIndex((index) => (index + 1) % commandItems.length)
                return
              }
              if (event.key === 'ArrowUp') {
                event.preventDefault()
                setCommandIndex((index) => (index - 1 + commandItems.length) % commandItems.length)
                return
              }
              if (event.key === 'Tab') {
                event.preventDefault()
                setDraft(`/${commandItems[at].key}`)
                return
              }
              if (event.key === 'Escape') {
                event.preventDefault()
                setDraft('')
                return
              }
              if (event.key === 'Enter' && !event.shiftKey &&
                  !composingRef.current && !event.nativeEvent.isComposing &&
                  Date.now() - compositionEndedAt.current >= 50) {
                event.preventDefault()
                void runCommand(`/${commandItems[at].key}`)
                return
              }
            }
            if (event.key !== 'Enter' || event.shiftKey) return
            // While composing, both the ref and the event say so. After it, Safari delivers
            // the committing Enter as a plain keydown with the composition already ended —
            // there is no `isComposing` to read and `keyCode === 229` is deprecated, so the
            // only honest signal left is "an Enter this soon after compositionend is the one
            // that committed it". Fifty milliseconds is far below a second press.
            if (composingRef.current || event.nativeEvent.isComposing) return
            if (Date.now() - compositionEndedAt.current < 50) return
            event.preventDefault()
            void send()
          }}
        />
        <PresetCommands
          open={commandItems.length > 0}
          items={commandItems}
          index={Math.min(commandIndex, Math.max(0, commandItems.length - 1))}
          anchor={composerRef}
          onPick={(preset) => void runCommand(`/${preset.key}`)}
        />
        <div className="wb-composer-bar">
          {/* What the agent has been told to keep. The list opens upward: memory across
              threads, and the notes of the thread in hand. */}
          <div className="wb-composer-context">
            <MemoryMenu
              hasConversation={Boolean(activeId)}
              onOpen={(scope) => {
                setScratchScope(scope)
                setScratchOpen(true)
              }}
            />
            {/* What this thread has installed, in the order the prompt reads it. The composer is the
                only place that can change it, so the state belongs next to it — and so does the way
                to take one back: clicking it is the same command as `/-key`. */}
            {presets.installed.map((one) => (
              <button
                key={one.id}
                type="button"
                className="wb-hint wb-preset-chip"
                title={t('workbench.presetDropHint')}
                onClick={() => void dropInstalled(one.key)}
              >
                {one.title}
              </button>
            ))}
            {/* Named but not installed yet: they go on the same row, marked, because the question a
                reader has is "what does this thread run under", not "what is in the database". */}
            {pendingPresets.map((one) => (
              <button
                key={`pending-${one.action}-${one.key}`}
                type="button"
                className="wb-hint wb-preset-chip"
                data-pending="true"
                data-drop={one.action === 'drop' || undefined}
                title={t('workbench.presetDeferred')}
                onClick={() => setPendingPresets((staged) => staged.filter((it) => it !== one))}
              >
                {one.title}
              </button>
            ))}
          </div>
          <div className="wb-composer-actions">
            {composerReady ? null : <span className="wb-hint">{t('workbench.noModels')}</span>}
            <ContextRing context={messages.data?.context} />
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
            onClick={agentsMode ? openChatWorkspace : newChat}
          >
            <PlusIcon size={18} />
          </button>
          <div className="wb-rail-divider" />
          <div className="wb-rail-links">
            <button
              type="button"
              className="wb-rail-btn"
              aria-label={t('nav.workbench')}
              aria-pressed={!agentsMode && !docsMode}
              onClick={() => {
                if (agentsMode) openChatWorkspace()
                else if (docsMode) navigate('/')
                else setNavCollapsed(false)
              }}
            >
              <WorkbenchIcon size={18} />
            </button>
            <button
              type="button"
              className="wb-rail-btn"
              aria-label={t('docs.title')}
              aria-pressed={docsMode}
              onClick={() => navigate('/doc')}
            >
              <NotePenIcon size={18} />
            </button>
            <button
              type="button"
              className="wb-rail-btn"
              aria-label={t('presets.title')}
              onClick={() => navigate('/presets')}
            >
              <KeyIcon size={18} />
            </button>
            <button
              type="button"
              className="wb-rail-btn"
              aria-label={t('agents.title')}
              aria-pressed={agentsMode}
              onClick={openAgentList}
            >
              <RobotIcon size={18} />
            </button>
          </div>
          <div className="wb-rail-bottom">
            {user ? (
              <Menu
                label={t('layout.accountMenu')}
                panelWidth={232}
                trigger={<Avatar name={user.name} size={28} plain />}
                header={
                  <>
                    <p className="menu-panel-header-name">{user.name}</p>
                    <p className="menu-panel-header-meta">{user.email || `@${user.username}`}</p>
                  </>
                }
                selects={[
                  {
                    label: t('layout.language'),
                    value: locale,
                    options: [
                      { value: 'zh', label: '中文' },
                      { value: 'en', label: 'English' },
                    ],
                    onChange: (value) => setLocale(value as typeof locale),
                  },
                  {
                    label: t('layout.appearance'),
                    value: themeChoice,
                    options: [
                      { value: 'light', label: t('layout.themeLight') },
                      { value: 'dark', label: t('layout.themeDark') },
                    ],
                    onChange: (value) => setThemeChoice(value as ThemeChoice),
                  },
                ]}
                items={[
                  {
                    label: t('layout.signOut'),
                    icon: <LogOutIcon size={14} />,
                    onSelect: () => logout(),
                  },
                ]}
              />
            ) : null}
          </div>
        </div>

        {presetsMode ? (
          <div className="wb-panel">
            <PresetsPanel
              items={presetsQuery.data?.items ?? []}
              loading={presetsQuery.isPending}
              activeKey={routedPresetKey}
              spaces={spacesQuery.data?.items ?? []}
              onSelect={(one) => {
                setCreatingPreset(false)
                navigate(`/presets/${encodeURIComponent(one.key)}`)
              }}
              onNew={() => {
                setCreatingPreset(true)
                navigate('/presets')
              }}
              onCollapse={() => setNavCollapsed((collapsed) => !collapsed)}
            />
          </div>
        ) : docsMode ? (
          <div className="wb-panel">
            <DocumentsPanel
              items={documentsQuery.data?.items ?? []}
              loading={documentsQuery.isPending}
              activeSlug={routedSlug ?? null}
              groups={(groupsQuery.data?.items ?? []).map((group) => ({
                id: group.id,
                name: group.name,
              }))}
              onSelect={openDocument}
              onNew={(parentId, format, groupId) => void createDocument(parentId, format, groupId)}
              onMove={(slug, parentId, beforeId) => void moveDocument(slug, parentId, beforeId)}
              onMoveHome={moveDocumentHome}
              viewerId={user?.id ?? null}
              onDelete={deleteDocument}
              onCollapse={() => setNavCollapsed((collapsed) => !collapsed)}
            />
          </div>
        ) : agentsMode ? (
          <div className="wb-panel">
            <AgentsPanel
              items={agentsQuery.data?.items ?? []}
              loading={agentsQuery.isPending}
              activeId={routedAgentId ?? null}
              creating={creatingAgent}
              canCreate={can('ai:agents:create')}
              onSelect={openAgent}
              onNew={openNewAgent}
              onCollapse={() => setNavCollapsed((collapsed) => !collapsed)}
            />
          </div>
        ) : (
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
          <div
            className="wb-panel-scroll"
            onScroll={(event) => {
              const node = event.currentTarget
              const nearBottom = node.scrollHeight - node.scrollTop - node.clientHeight < 240
              if (nearBottom && conversations.hasNextPage && !conversations.isFetchingNextPage) {
                void conversations.fetchNextPage()
              }
            }}
          >
            {conversations.isPending ? (
              <div className="wb-blank">
                <Spinner />
              </div>
            ) : items.length === 0 ? (
              <p className="wb-nav-empty">{t('workbench.emptyDescription')}</p>
            ) : (
              <>
                {items.map((item) => (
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
                      // On a phone the panel is a drawer over the thread: choosing a
                      // conversation means being done with it.
                      if (window.innerWidth < 768) setNavCollapsed(true)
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
                ))}
                {/* A line of the next page as the reader reaches it, rather than a button:
                    the list is a history, and histories are scrolled. */}
                {conversations.hasNextPage ? (
                  <p className="wb-nav-more">
                    {conversations.isFetchingNextPage ? <Spinner /> : null}
                  </p>
                ) : null}
              </>
            )}
          </div>
        </div>
        )}
      </div>

      {presetsMode ? (
        creatingPreset || editingPreset ? (
          <PresetEditor
            key={creatingPreset ? 'new' : (editingPreset?.id ?? 'new')}
            preset={creatingPreset ? null : editingPreset}
            spaces={spacesQuery.data?.items ?? []}
            onSaved={(saved) => {
              setCreatingPreset(false)
              navigate(`/presets/${encodeURIComponent(saved.key)}`)
            }}
            onDeleted={() => {
              setCreatingPreset(false)
              navigate('/presets')
            }}
            onBack={() => {
              setCreatingPreset(false)
              navigate('/presets')
            }}
          />
        ) : (
          <div className="ag-empty-main">
            <span className="ag-empty-glyph">
              <KeyIcon size={26} />
            </span>
            <h1 className="ag-empty-title">{t('presets.landingTitle')}</h1>
            <p className="ag-empty-text">{t('presets.landingText')}</p>
            <Button
              variant="primary"
              icon={<PlusIcon size={14} />}
              onClick={() => setCreatingPreset(true)}
            >
              {t('presets.new')}
            </Button>
          </div>
        )
      ) : docsMode ? (
        routedSlug ? (
          <DocumentEditor key={routedSlug} slug={routedSlug} onSaved={() => undefined} />
        ) : (
          <div className="ag-empty-main">
            <span className="ag-empty-glyph">
              <NotePenIcon size={26} />
            </span>
            <h1 className="ag-empty-title">{t('docs.landingTitle')}</h1>
            <p className="ag-empty-text">{t('docs.landingText')}</p>
            <Button
              variant="primary"
              icon={<PlusIcon size={14} />}
              onClick={() => void createDocument(null, 'markdown', null)}
            >
              {t('docs.new')}
            </Button>
          </div>
        )
      ) : agentsMode ? (
        routedAgentId || creatingAgent ? (
          <AgentEditor
            key={routedAgentId ?? 'new'}
            agentId={routedAgentId}
            providers={providers.data?.items ?? []}
            onDirtyChange={setAgentDirty}
            onSaved={(agent) => {
              setAgentDirty(false)
              if (creatingAgent) navigate(`/agents/${agent.id}`, { replace: true })
            }}
            onDeleted={() => {
              setAgentDirty(false)
              navigate('/agents')
            }}
            onStartChat={(conversationId) => {
              setAgentDirty(false)
              navigate(`/c/${conversationId}`)
            }}
            onBack={() => {
              setAgentDirty(false)
              navigate('/agents')
            }}
          />
        ) : (
          <div className="ag-empty-main">
            <span className="ag-empty-glyph">
              <RobotIcon size={26} />
            </span>
            <h1 className="ag-empty-title">{t('agents.landingTitle')}</h1>
            <p className="ag-empty-text">{t('agents.landingDescription')}</p>
            {can('ai:agents:create') ? (
              <Button
                variant="primary"
                icon={<PlusIcon size={14} />}
                onClick={openNewAgent}
              >
                {t('agents.new')}
              </Button>
            ) : null}
          </div>
        )
      ) : (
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
          {active?.agentName ? (
            <span className="wb-agent-chip" title={t('agents.agentBadge')}>
              <RobotIcon size={12} />
              <span>{active.agentName}</span>
            </span>
          ) : null}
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
            <div
              className="wb-scroll"
              ref={scrollRef}
              onScroll={(event) => {
                const node = event.currentTarget
                // A line of slack: a rounding error or a trackpad that stopped a pixel short is
                // still the bottom as far as the reader is concerned.
                atBottom.current = node.scrollHeight - node.scrollTop - node.clientHeight < 32
              }}
            >
              <div className="wb-thread">
                {messages.isPending ? (
                  <div className="wb-blank">
                    <Spinner />
                  </div>
                ) : shown.length === 0 && !streaming ? (
                  <div className="wb-starters">
                    {activeStarters.length > 0 ? (
                      <div className="wb-starter-block">
                        <p className="wb-starter-label">{t('agents.startWith')}</p>
                        <div className="wb-starter-list">
                          {activeStarters.map((starter) => (
                            <button
                              key={starter}
                              type="button"
                              className="wb-starter"
                              onClick={() => {
                                setDraft(starter)
                                requestAnimationFrame(() => composerRef.current?.focus())
                              }}
                            >
                              {starter}
                            </button>
                          ))}
                        </div>
                      </div>
                    ) : (
                      <p className="wb-hint">{t('workbench.placeholder')}</p>
                    )}
                  </div>
                ) : (
                  pairs.map((pair, index) => (
                    <div className="wb-pair" key={pair[0].id}>
                      {/* Where the cut is being made, drawn before the summary exists so the
                          wait has a reason on screen. It sits above this turn because the cut
                          is always before the last thing the person said. */}
                      {index === pairs.length - 1 && compacting ? (
                        <article className="wb-msg wb-msg-summary">
                          <CompactionSeam running />
                        </article>
                      ) : null}
                      {segmentsOf(pair).map((segment) =>
                        Array.isArray(segment) ? (
                          // The tools of one step, in the order they were called. One call is a
                          // row; several are a line that counts them, because three rows is a
                          // paragraph of machinery between a question and its answer.
                          <article key={segment[0].id} className="wb-msg wb-msg-tool">
                            {segment.length > 1 ? (
                              <ToolTimeline
                                messages={segment}
                                pendingCallId={pending?.id}
                                onOpenPage={openArtifact}
                              />
                            ) : (
                              <ToolCall
                                message={segment[0]}
                                pendingCallId={pending?.id}
                                onOpenPage={openArtifact}
                              />
                            )}
                          </article>
                        ) : segment.replacesThrough ? (
                          // A summary is a message the harness wrote for the model, not
                          // something the person said: it reads as a seam in the transcript,
                          // and its first paragraph is addressed to a reader that is not here.
                          <article key={segment.id} className="wb-msg wb-msg-summary">
                            <CompactionSeam content={segment.content} />
                          </article>
                        ) : (
                          <article
                            key={segment.id}
                            className={`wb-msg ${
                              segment.role === 'user' ? 'wb-msg-user' : 'wb-msg-agent'
                            }`}
                            // A step that called a tool said nothing: its row is the working-out
                            // and nothing else, which is a different shape from a reply.
                            data-sole={
                              segment.role === 'assistant' && !segment.content.trim()
                                ? 'reasoning'
                                : undefined
                            }
                          >
                            <div className="wb-turn">
                              {segment.role === 'user' ? (
                                <div
                                  className="wb-bubble"
                                  data-sending={segment.id === pendingUser?.id || undefined}
                                >
                                  {segment.content}
                                </div>
                              ) : (
                                <>
                                  <Thinking text={segment.reasoning ?? ''} active={false} />
                                  {segment.content.trim() ? (
                                    <div className="wb-bubble">
                                      <Markdown text={segment.content} />
                                    </div>
                                  ) : null}
                                </>
                              )}
                            </div>
                            {/* Outside the turn on purpose: the row belongs to the reply, not to
                                the sentence, so it takes the column's width instead of being
                                squeezed into a two-word bubble. */}
                            {segment.role === 'assistant' &&
                            segment.content.trim() &&
                            segment === replyOf(pair) &&
                            !(index === pairs.length - 1 && turnInFlight) ? (
                              <MessageActions
                                message={segment}
                                latest={segment.id === latestReply}
                                onRate={(rating) => rate(segment.id, rating)}
                              />
                            ) : null}
                          </article>
                        ),
                      )}
                      {/* The reply still arriving is the other half of its own turn, so it
                          sits inside the pair rather than below the whole transcript. */}
                      {index === pairs.length - 1 &&
                      (streaming ||
                        reasoning ||
                        liveSteps.length > 1 ||
                        (sending && !compacting)) ? (
                        <article className="wb-msg wb-msg-agent">
                          <div className="wb-turn">
                            {liveSteps.slice(0, -1).map((step, at) => (
                              <div key={at} className="wb-live-step">
                                <Thinking text={step.reasoning} active={false} />
                                {step.text ? (
                                  <div className="wb-bubble">
                                    <Markdown text={step.text} />
                                  </div>
                                ) : null}
                              </div>
                            ))}
                            <Thinking
                              text={reasoning}
                              active={thinkingActive}
                              elapsed={reasoningSeconds}
                              stalled={stalled}
                            />
                            {streaming ? (
                              <div className="wb-bubble">
                                <Markdown text={streaming} streaming />
                              </div>
                            ) : reasoning ? null : (
                              <p className="wb-hint">{t('workbench.thinking')}</p>
                            )}
                          </div>
                        </article>
                      ) : null}
                    </div>
                  ))
                )}
              </div>
            </div>

            {pending ? (
              hiddenQuestion === pending.id ? (
                <div className="wb-option-band" data-collapsed="true">
                  <button
                    type="button"
                    className="wb-option-reopen"
                    onClick={() => setHiddenQuestion(null)}
                    title={t('workbench.expandQuestion')}
                  >
                    <ChevronUpIcon size={15} />
                    <span>{t('workbench.expandQuestion')}</span>
                  </button>
                </div>
              ) : pending.options && pending.options.length > 0 ? (
                <div className="wb-option-band">
                  <OptionList
                    question={pending.question}
                    options={pending.options}
                    multiple={pending.multiple ?? false}
                    pending={sending}
                    onConfirm={(answer) => void send(answer)}
                    onSkip={() => void skip()}
                    onHide={() => setHiddenQuestion(pending.id)}
                  />
                </div>
              ) : (
                <div className="wb-option-band">
                  <div className="wb-option-list" data-state="open">
                    <div className="wb-option-top">
                      <p className="wb-option-head">{pending.question}</p>
                    </div>
                    <div className="wb-option-footer">
                      <span className="wb-option-count">{t('workbench.answerInComposer')}</span>
                      <div className="wb-option-actions">
                        <button
                          type="button"
                          className="wb-option-skip"
                          disabled={sending}
                          onClick={() => void skip()}
                        >
                          {t('workbench.skip')}
                        </button>
                      </div>
                    </div>
                  </div>
                </div>
              )
            ) : null}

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
      )}

      <ScratchpadDialog
        open={scratchOpen}
        onClose={() => setScratchOpen(false)}
        conversationId={activeId}
        initialScope={scratchScope}
      />

      {!agentsMode && !docsMode && artifactsOpen ? (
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
          <ArtifactsPanel
            width={artifactsWidth}
            expanded={artifactsExpanded}
            tabs={strip}
            activeId={openTab?.id ?? null}
            onActivate={setActiveTab}
            onCloseTab={closeTab}
            onNewTab={newTab}
            onToggleExpanded={() => setArtifactsExpanded((expanded) => !expanded)}
            onClose={closeArtifacts}
            onOpenFull={
              openTab?.slug
                ? () => {
                    // The page takes the window; the column was a way of looking at it from here.
                    navigate(`/doc/${encodeURIComponent(openTab.slug!)}`)
                  }
                : undefined
            }
          >
            {openTab?.slug ? (
              <DocumentEditor
                key={openTab.slug}
                slug={openTab.slug}
                variant="panel"
                onSaved={() => undefined}
              />
            ) : (
              <PagePicker
                pages={documentsQuery.data?.items ?? []}
                loading={documentsQuery.isPending}
                onPick={openArtifact}
              />
            )}
          </ArtifactsPanel>
        </>
      ) : null}

      <Modal
        open={pendingAgent !== null}
        onClose={() => setPendingAgent(null)}
        title={t('agents.unsavedTitle')}
        description={t('agents.unsavedDescription')}
        footer={
          <>
            <Button variant="secondary" onClick={() => setPendingAgent(null)}>
              {t('agents.keepEditing')}
            </Button>
            <Button variant="danger" onClick={() => resolvePending(true)}>
              {t('agents.discard')}
            </Button>
          </>
        }
      >
        {pendingAgent && !['new', 'chat'].includes(pendingAgent) ? (
          <p className="ag-modal-name">
            {(() => {
              const agent = agentsQuery.data?.items.find((item) => item.id === pendingAgent)
              return agent ? localizedText(agent.name, agent.defaultLocale, locale) : ''
            })()}
          </p>
        ) : null}
      </Modal>
    </div>
  )
}

// An option list is rows, not chips, and it carries no heading: the question is the
// assistant's message. One pick commits on the spot; several gather checks and commit on
// confirm. Three ways out of it: confirm hands the model a value, skip hands it nothing,
// and hiding the panel is a local act that leaves the turn parked on the server.
function OptionList({
  question,
  options,
  multiple,
  pending,
  onConfirm,
  onSkip,
  onHide,
}: {
  question: string
  options: { label: string; description?: string }[]
  multiple: boolean
  pending: boolean
  onConfirm: (answer: string) => void
  onSkip: () => void
  onHide: () => void
}) {
  const { t } = useI18n()
  const [checked, setChecked] = useState<string[]>([])
  const [ownAnswer, setOwnAnswer] = useState('')
  const [chosen, setChosen] = useState<string[] | null>(null)
  const [skipped, setSkipped] = useState(false)

  const settled = chosen !== null || skipped
  const state = settled ? 'receipt' : pending ? 'pending' : 'open'
  // A written answer matches no row, so the receipt is the chosen options plus that answer.
  const written = chosen?.filter((label) => !options.some((option) => option.label === label)) ?? []
  const rows = chosen
    ? options.filter((option) => chosen.includes(option.label))
    : options

  const commit = (labels: string[]) => {
    setChosen(labels)
    onConfirm(labels.join(', '))
  }

  const confirmable = multiple ? checked.length > 0 : ownAnswer.trim() !== ''

  return (
    <div className="wb-option-list" data-state={state} role="group" aria-label={question}>
      <div className="wb-option-top">
        <p className="wb-option-head">{question}</p>
        <button
          type="button"
          className="wb-option-hide"
          title={t('workbench.collapseQuestion')}
          aria-label={t('workbench.collapseQuestion')}
          onClick={onHide}
        >
          <ChevronDownIcon size={15} />
        </button>
      </div>
      {skipped ? (
        <div className="wb-option-row" data-selected>
          <span className="wb-option-text">
            <span className="wb-option-label">{t('workbench.skipped')}</span>
          </span>
        </div>
      ) : null}
      {rows.map((option) => {
        const selected = chosen !== null || checked.includes(option.label)
        return (
          <button
            key={option.label}
            type="button"
            className="wb-option-row"
            data-selected={selected || undefined}
            disabled={pending || settled}
            onClick={() => {
              if (!multiple) {
                commit([option.label])
                return
              }
              setChecked((current) =>
                current.includes(option.label)
                  ? current.filter((label) => label !== option.label)
                  : [...current, option.label],
              )
            }}
          >
            {multiple ? (
              <span
                className="wb-option-box"
                data-checked={checked.includes(option.label) || undefined}
                aria-hidden="true"
              />
            ) : null}
            <span className="wb-option-text">
              <span className="wb-option-label">{option.label}</span>
              {option.description ? (
                <span className="wb-option-desc">{option.description}</span>
              ) : null}
            </span>
            {chosen ? <CheckIcon size={14} /> : null}
          </button>
        )
      })}
      {settled ? null : (
        <div className="wb-option-write">
          <input
            className="wb-option-input"
            value={ownAnswer}
            placeholder={t('workbench.answerOwn')}
            aria-label={t('workbench.answerOwn')}
            disabled={pending}
            onChange={(event) => setOwnAnswer(event.target.value)}
          />
        </div>
      )}
      {chosen !== null && written.length > 0 ? (
        <div className="wb-option-row" data-selected>
          <span className="wb-option-text">
            <span className="wb-option-label">{written.join(', ')}</span>
          </span>
          <CheckIcon size={14} />
        </div>
      ) : null}
      {settled ? null : (
        <div className="wb-option-footer">
          <span className="wb-option-count">
            {multiple ? t('workbench.selectedOf', { count: checked.length, total: options.length }) : ''}
          </span>
          <div className="wb-option-actions">
            <button
              type="button"
              className="wb-option-skip"
              disabled={pending}
              onClick={() => {
                setSkipped(true)
                onSkip()
              }}
            >
              {t('workbench.skip')}
            </button>
            <button
              type="button"
              className="wb-option-confirm"
              disabled={pending || !confirmable}
              onClick={() => commit(multiple ? checked : [ownAnswer.trim()])}
            >
              {t('workbench.confirm')}
            </button>
          </div>
        </div>
      )}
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
  // The trigger names the model, not the endpoint: which provider serves it is a fact about
  // the row in the list, not something to read every time the box is looked at.
  const label = model
    ? model.displayName || model.id
    : (fallbackLabel ?? t('workbench.noModels'))

  // One group per provider, in the order the models were offered: a flat list of twelve names
  // from three endpoints is a list you have to read, a grouped one is a list you scan.
  // Keyed by id, labelled by name: two endpoints can be called the same thing, and a group
  // that merges them would be a group you cannot tell apart.
  const groups: { id: string; name: string; items: ModelChoice[] }[] = []
  for (const choice of choices) {
    const last = groups.at(-1)
    if (last?.id === choice.providerId) last.items.push(choice)
    else groups.push({ id: choice.providerId, name: choice.providerName, items: [choice] })
  }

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
            {groups.map((group) => (
              <div className="wb-popover-group" key={group.id}>
                <div className="wb-popover-group-label">{group.name}</div>
                {group.items.map((choice) => {
                  const selected =
                    current?.providerId === choice.providerId &&
                    current?.model?.id === choice.model.id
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
                        <span className="wb-popover-row-meta">
                          {choice.model.contextWindows.at(-1)?.label ?? ''}
                        </span>
                      </span>
                      {selected ? <CheckIcon size={14} /> : null}
                    </button>
                  )
                })}
              </div>
            ))}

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

// The tabs beside a conversation survive a reload: what somebody was working on is not a transient,
// and neither is which of the things they had open they were looking at.
//
// The value used to be a single slug. It is read as one when it does not parse as this shape, so a
// browser that was open before tabs existed still finds its page.
const ARTIFACT_KEY = 'facetivo.artifact'

// What a tab holds on this side: a page, or nothing yet. The panel is handed a label instead,
// because the strip should not have to know that a tab is a page.
interface OpenTab {
  id: string
  slug: string | null
}

interface ArtifactState {
  tabs: OpenTab[]
  active: string | null
}

function restoreArtifacts(): ArtifactState {
  try {
    const stored = localStorage.getItem(ARTIFACT_KEY)
    if (!stored) return { tabs: [], active: null }
    if (!stored.startsWith('{')) return { tabs: [{ id: 'tab-0', slug: stored }], active: 'tab-0' }
    const state = JSON.parse(stored) as Partial<ArtifactState>
    const tabs = Array.isArray(state.tabs)
      ? state.tabs.filter((tab): tab is OpenTab => Boolean(tab) && typeof tab.id === 'string')
      : []
    const active = tabs.some((tab) => tab.id === state.active) ? (state.active ?? null) : null
    return { tabs, active: active ?? tabs[0]?.id ?? null }
  } catch {
    return { tabs: [], active: null }
  }
}

function rememberArtifacts(tabs: OpenTab[], active: string | null): void {
  try {
    if (tabs.length === 0) localStorage.removeItem(ARTIFACT_KEY)
    else localStorage.setItem(ARTIFACT_KEY, JSON.stringify({ tabs, active }))
  } catch {
    // A browser that refuses storage simply forgets; nothing here is a source of truth.
  }
}

// The page tools that change a page, as opposed to the ones that only look at one.
const WRITES = new Set(['document_write', 'document_edit', 'document_insert'])

/** The slug a write answered with. A page created by a run was called without one. */
function writtenPage(content: string): string | null {
  try {
    const payload = JSON.parse(content) as { slug?: unknown }
    return typeof payload.slug === 'string' && payload.slug ? payload.slug : null
  } catch {
    return null
  }
}
