import { type ReactNode, useEffect, useId, useMemo, useRef, useState } from 'react'
import { useAuth } from '@console/state/auth'
import { useSpaceOrNull } from '../../state/space'
import { createPortal } from 'react-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Button,
  Combobox,
  EmptyState,
  Field,
  IconButton,
  InfoTip,
  Input,
  Menu,
  Modal,
  Select,
  Spinner,
  Tabs,
  Textarea,
  Toggle,
} from '@console/components/ui'
import {
  ChevronRightIcon,
  CloseIcon,
  EyeIcon,
  MaximizeIcon,
  MoreIcon,
  PlusIcon,
  TrashIcon,
  WorkbenchIcon,
} from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { useContentLanguage } from '@console/state/contentLanguage'
import { LocalizedContent } from '@console/components/LocalizedContent'
import { press } from '@console/lib/analytics'
import { catalogs, isLocale, type Locale } from '@console/i18n/locales'
import { ApiError, workbenchApi as api } from '@console/lib/api'
import { localizedText } from '@console/lib/text'
import { validateFields } from '@console/lib/validation'
import { useToast } from '@console/state/toast'
import type {
  Agent,
  AgentPayload,
  AgentVisibility,
  Provider,
  ReasoningEffort,
  StarterSets,
  ToolInfo,
} from '@console/types'
import AgentGlyph, { AGENT_ICONS } from './AgentGlyph'
import { AgentToolGroups, type ToolGroup } from './AgentToolGroups'
import { useAgentSettingSummaries } from './useAgentSettingSummaries'
import { AgentDataScopeDialog } from './AgentDataScopeDialog'
import { AgentMetricPatternsDialog } from './AgentMetricPatternsDialog'
import { HandbookDefaultsDrawer } from '../HandbookDefaultsDrawer'
import ShareAgentDialog from './ShareAgentDialog'
import { OutboundChannels } from '../../pages/integrations/OutboundChannels'
import { externalToolKeys } from '../../pages/external-tools/externalToolsModel'
import '../../pages/configuration.css'
import './agent-editor.css'

const MAX_STARTERS = 4
const MAX_PROMPT = 32000
const fieldLocations = [
  { field: 'name', section: 'identity', control: 'ag-name' },
  { field: 'description', section: 'identity', control: 'ag-description' },
  { field: 'icon', section: 'identity' },
  { field: 'providerId', section: 'model', control: 'ag-provider' },
  { field: 'modelId', section: 'model', control: 'ag-model-id' },
  { field: 'contextWindow', section: 'model', control: 'ag-context' },
  { field: 'reasoningEffort', section: 'model', control: 'ag-effort' },
  { field: 'systemPrompt', section: 'instructions', control: 'ag-prompt' },
  { field: 'tools', section: 'tools' },
  { field: 'externalTools', section: 'tools' },
  { field: 'starters', section: 'starters' },
  { field: 'visibility', section: 'settings', control: 'ag-visibility' },
] as const
type FieldLocation = typeof fieldLocations[number]
export type AgentTab = 'configuration' | 'tools' | 'settings'

// The content languages are the interface languages: a language the editor cannot show is not a
// language an author can write. `locales` comes from the i18n catalog, which is the other half of
// the server's domain.ContentLocales list.

function AgentSettingRow({ title, help, summary, action, error, notice }: {
  title: string
  help?: string
  summary?: string
  action?: ReactNode
  error?: ReactNode
  notice?: string
}) {
  return <div className="ag-setting-row">
    <div className="heading-with-info">
      <h3 className="ag-setting-name">{title}</h3>
      {help ? <InfoTip label={title}>{help}</InfoTip> : null}
    </div>
    {action || summary ? <div className="ag-setting-action">
      {summary ? <span className="ag-setting-summary" title={summary}>{summary}</span> : null}{action}
    </div> : null}
    {notice ? <p className="ag-setting-notice ag-note">{notice}</p> : null}
    {error}
  </div>
}

interface FormState {
  name: Record<string, string>
  description: Record<string, string>
  systemPrompt: string
  defaultLocale: Locale
  icon: string
  providerId: string
  modelId: string
  contextWindow: number
  reasoningEffort: ReasoningEffort
  // A switch, not a list, because "every tool" and "no tools" are different answers and a list
  // cannot say both. Off, `tools` is the exact allowlist.
  toolsAll: boolean
  tools: string[]
  externalTools: string[]
  asks: boolean
  starters: StarterSets
  visibility: AgentVisibility
}

interface Props {
  agentId?: string
  providers: Provider[]
  providersPending?: boolean
  providersError?: string
  onRetryProviders?: () => void
  /** The space a new agent is made in: an empty id is the person's own, otherwise a group. */
  home: string
  homeName: string
  onDirtyChange: (dirty: boolean) => void
  onSaved: (agent: Agent, dirty: boolean) => void
  onDeleted: () => void
  onStartChat: (conversationId: string, groupId?: string) => void
  /** The way out of a page that could not be opened: the list this agent was chosen from. */
  onBack: () => void
  /** The page's title row, where this editor is one surface of a page rather than the page. */
  headSlot?: HTMLElement | null
  selectedTab?: AgentTab
  onTabChange?: (tab: AgentTab) => void
  outboundLinked?: boolean
  onCloseOutboundLink?: () => void
}

const emptyForm = (defaultLocale: Locale): FormState => ({
  name: {},
  description: {},
  systemPrompt: '',
  defaultLocale,
  icon: 'robot',
  providerId: '',
  modelId: '',
  contextWindow: 0,
  reasoningEffort: '',
  toolsAll: true,
  tools: [],
  externalTools: [],
  asks: true,
  starters: {},
  visibility: 'private',
})

function formOf(agent: Agent): FormState {
  return {
    name: agent.name ?? {},
    description: agent.description ?? {},
    systemPrompt: agent.systemPrompt ?? '',
    defaultLocale: isLocale(agent.defaultLocale) ? agent.defaultLocale : 'en',
    icon: agent.icon || 'robot',
    providerId: agent.providerId,
    modelId: agent.modelId,
    contextWindow: agent.contextWindow,
    reasoningEffort: agent.reasoningEffort,
    toolsAll: agent.tools === null,
    tools: agent.tools ?? [],
    externalTools: agent.externalTools ?? [],
    asks: agent.asks,
    starters: agent.starters ?? {},
    visibility: agent.visibility ?? 'private',
  }
}

function payloadOf(form: FormState): AgentPayload {
  const trimText = (values: Record<string, string>) => {
    const out: Record<string, string> = {}
    for (const [language, value] of Object.entries(values)) {
      if (value.trim()) out[language] = value.trim()
    }
    return out
  }
  const starters: StarterSets = {}
  for (const [language, values] of Object.entries(form.starters)) {
    const items = values
      .map((starter) => starter.trim())
      .filter(Boolean)
      .slice(0, MAX_STARTERS)
    if (items.length > 0) starters[language] = items
  }
  return {
    name: trimText(form.name),
    description: trimText(form.description),
    systemPrompt: form.systemPrompt.trim(),
    defaultLocale: form.defaultLocale,
    icon: form.icon,
    providerId: form.providerId,
    modelId: form.modelId,
    contextWindow: form.contextWindow,
    reasoningEffort: form.reasoningEffort,
    tools: form.toolsAll ? null : form.tools,
    externalTools: form.externalTools,
    asks: form.asks,
    starters,
    visibility: form.visibility,
  }
}

// Language keys are insertion-ordered, and an author adding "en" after "zh" must not make the
// form look dirty. Normalize the map before comparing two forms.
function signatureOf(form: FormState): string {
  const sorted = (values: Record<string, string>) =>
    Object.keys(values)
      .sort()
      .reduce<Record<string, string>>((out, language) => {
        out[language] = values[language]
        return out
      }, {})
  const starters = Object.keys(form.starters)
    .sort()
    .reduce<StarterSets>((sets, language) => {
      sets[language] = form.starters[language]
      return sets
    }, {})
  return JSON.stringify({
    ...form,
    name: sorted(form.name),
    description: sorted(form.description),
    starters,
  })
}

/**
 * The editor half of the master-detail page. It is one scrolling column of sections — identity,
 * starters, model, instructions, tools, sharing, advanced — with a sticky bar naming the agent and
 * a strip of section links under it. Identity and starters sit together because they share the
 * content-language switch above; the rest is configuration and behaviour.
 */
export default function AgentEditor({
  agentId,
  providers,
  providersPending = false,
  providersError,
  onRetryProviders,
  home,
  homeName,
  onDirtyChange,
  onSaved,
  onDeleted,
  onStartChat,
  onBack,
  headSlot,
  selectedTab,
  onTabChange,
  outboundLinked,
  onCloseOutboundLink,
}: Props) {
  const { t, errorText, fieldText, locale } = useI18n()
  const { push } = useToast()
  const queryClient = useQueryClient()
  const { user } = useAuth()
  const space = useSpaceOrNull()
  const [createdId, setCreatedId] = useState<string>()
  const editingId = agentId ?? createdId
  const creating = !editingId

  const agentQuery = useQuery({
    queryKey: ['agent', editingId],
    queryFn: () => api.getAgent(editingId!),
    enabled: Boolean(editingId),
  })
  const toolsQuery = useQuery({
    queryKey: ['tools'],
    queryFn: api.listTools,
    staleTime: 5 * 60 * 1000,
  })
  const agent = agentQuery.data?.agent

  const [form, setForm] = useState<FormState>(() => emptyForm(locale))
  const contentLocale = useContentLanguage() ?? form.defaultLocale
  const [baseline, setBaseline] = useState<string | null>(null)
  const [touched, setTouched] = useState(false)
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [selectedLanguage, setSelectedLanguage] = useState<Locale>()
  const [addedLanguages, setAddedLanguages] = useState<Locale[]>([])
  const [focusError, setFocusError] = useState<FieldLocation>()
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [shareOpen, setShareOpen] = useState(false)
  const [scopeOpen, setScopeOpen] = useState(false)
  const [metricPatternsOpen, setMetricPatternsOpen] = useState(false)
  const [handbookOpen, setHandbookOpen] = useState(false)
  const [outboundOpen, setOutboundOpen] = useState(false)
  const [localTab, setLocalTab] = useState<AgentTab>('configuration')
  const activeTab = outboundLinked ? 'settings' : selectedTab ?? localTab
  const setActiveTab = onTabChange ?? setLocalTab
  const tabId = useId()
  const scrollArea = useRef<HTMLDivElement>(null)
  const starterList = useRef<HTMLDivElement>(null)
  const addStarter = useRef<HTMLButtonElement>(null)
  const interfaceLanguage = useRef(locale)
  interfaceLanguage.current = locale
  const currentForm = useRef(form)
  currentForm.current = form
  const appliedAgent = useRef<{ id: string; version: number } | null>(null)
  const saveVersion = useRef(0)
  const starting = useRef(false)
  const customTools = useRef<string[] | undefined>(undefined)
  const [reloadOpen, setReloadOpen] = useState(false)
  const [conflict, setConflict] = useState(false)
  const [promptExpanded, setPromptExpanded] = useState(false)
  const expandedPrompt = useRef<HTMLTextAreaElement>(null)

  const applyAgent = (nextAgent: Agent) => {
    const next = formOf(nextAgent)
    appliedAgent.current = { id: nextAgent.id, version: nextAgent.version }
    saveVersion.current = nextAgent.version
    customTools.current = undefined
    currentForm.current = next
    setForm(next)
    setBaseline(signatureOf(next))
    setTouched(false)
    setErrors({})
    setConflict(false)
  }

  useEffect(() => {
    if (!agent || agent.version === appliedAgent.current?.version && agent.id === appliedAgent.current?.id) return
    if (appliedAgent.current?.id === agent.id && baseline !== null && signatureOf(currentForm.current) !== baseline) {
      setConflict(true)
      return
    }
    applyAgent(agent)
  }, [agent, baseline])

  // A new agent is a blank form, even if the same component was showing an old one a moment ago.
  useEffect(() => {
    if (agentId) return
    setForm(emptyForm(interfaceLanguage.current))
    setBaseline(null)
    setTouched(false)
    setErrors({})
  }, [agentId])

  const choices = useMemo(() => {
    const rows: { provider: Provider; model: Provider['models'][number] }[] = []
    for (const provider of providers) {
      if (!provider.enabled) continue
      for (const model of provider.models) {
        if (model.enabled && model.purpose !== 'utility') rows.push({ provider, model })
      }
    }
    return rows
  }, [providers])

  const providerChoices = useMemo(() => {
    const seen = new Set<string>()
    return choices
      .filter((choice) => {
        if (seen.has(choice.provider.id)) return false
        seen.add(choice.provider.id)
        return true
      })
      .map((choice) => choice.provider)
  }, [choices])

  // A new agent starts on the first model available, with the largest window — the same defaults a
  // blank chat uses. This does not mark the form dirty: nobody typed it.
  useEffect(() => {
    if (editingId || form.providerId || choices.length === 0) return
    const first = choices[0]
    setForm((current) => ({
      ...current,
      providerId: first.provider.id,
      modelId: first.model.id,
      contextWindow: first.model.contextWindows.at(-1)?.value ?? 0,
      reasoningEffort: first.model.reasoningEfforts[0] ?? '',
    }))
  }, [editingId, choices, form.providerId])

  const savedProvider = providers.find((provider) => provider.id === form.providerId)
  const savedModel = savedProvider?.models.find((model) => model.id === form.modelId)
  const currentProvider = savedProvider?.enabled ? savedProvider : undefined
  const selectableProvider = providerChoices.some((provider) => provider.id === form.providerId)
  const models = useMemo(
    () =>
      (currentProvider?.models ?? []).filter(
        (model) => model.enabled && model.purpose !== 'utility',
      ),
    [currentProvider],
  )
  const currentModel = models.find((model) => model.id === form.modelId)
  const contextOptions = currentModel?.contextWindows ?? []
  const effortOptions = currentModel?.reasoningEfforts ?? []
  const contextUnavailable = form.contextWindow !== 0 && contextOptions.length > 0 &&
    !contextOptions.some((option) => option.value === form.contextWindow)
  const effortUnavailable = form.reasoningEffort !== '' && effortOptions.length > 0 &&
    !effortOptions.includes(form.reasoningEffort)

  const groups = useMemo(() => {
    const order: string[] = []
    const byProvider: Record<string, ToolInfo[]> = {}
    for (const tool of toolsQuery.data?.items ?? []) {
      if (!byProvider[tool.provider]) {
        byProvider[tool.provider] = []
        order.push(tool.provider)
      }
      byProvider[tool.provider].push(tool)
    }
    return order.map((provider) => ({ provider, items: byProvider[provider] }))
  }, [toolsQuery.data])
  const allToolNames = useMemo(
    () => groups.flatMap((group) => group.items.map((tool) => tool.name)),
    [groups],
  )
  const selectedTools = new Set(form.tools)
  // A shared agent is read-only: a grant is permission to use it, not to rewrite the instructions
  // somebody else is answerable for. The API enforces the same line; this only stops the page from
  // offering a save it would refuse.
  const readOnly = Boolean(editingId && agent && agent.access !== 'owner')
  const actualHomeName = !agent ? homeName : agent.groupId
    ? space?.groups.find((group) => group.id === agent.groupId)?.name
    : agent.ownerId === user?.id ? t('spaces.personal') : agent.ownerName
  const scopeGroup = agent?.groupId ?? (creating ? home : '')
  const externalCatalog = useQuery({ queryKey: externalToolKeys.catalog(scopeGroup), queryFn: () => api.externalToolCatalog(scopeGroup),
    enabled: activeTab === 'tools' && (!editingId || Boolean(agent && !readOnly)) })
  const externalGroups = useMemo(() => {
    const groups = new Map<string, ToolGroup>()
    for (const tool of externalCatalog.data?.items ?? []) {
      const provider = tool.connectionName
      const group = groups.get(provider) ?? { provider, label: provider, items: [] }
      group.items.push({ provider, name: tool.toolName, title: tool.name, description: tool.description, interactiveOnly: tool.interactiveOnly })
      groups.set(provider, group)
    }
    return [...groups.values()]
  }, [externalCatalog.data])
  const showOutbound = Boolean(agent && (agent.groupId ? agent.groupId === space?.homeKey : !readOnly && !space?.homeKey))
  const canEditOutbound = showOutbound && (!agent?.groupId || Boolean(space?.canManage))
  const canConfigureScope = Boolean(scopeGroup && scopeGroup === space?.homeKey && space.canEdit)
  const canConfigureMetrics = Boolean(agent && space && (scopeGroup ? canConfigureScope : !readOnly && space.personal))
  const settingsSummary = useAgentSettingSummaries(agent?.id ?? '', scopeGroup, {
    visible: activeTab === 'settings',
    editable: !readOnly,
    outbound: showOutbound,
    metrics: canConfigureMetrics,
    customScope: canConfigureScope && agent?.customDataScope === true,
  })

  const dirty =
    creating ? touched : baseline !== null && signatureOf(form) !== baseline
  const toolsReady = toolsQuery.data !== undefined
  const showSettings = !readOnly || showOutbound || Boolean(scopeGroup) || canConfigureMetrics
  const tab = activeTab === 'settings' && !showSettings ? 'configuration' : activeTab

  useEffect(() => {
    onDirtyChange(dirty)
  }, [dirty, onDirtyChange])

  useEffect(() => {
    if (!dirty) return
    const warn = (event: BeforeUnloadEvent) => {
      event.preventDefault()
      event.returnValue = ''
    }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [dirty])

  const patch = (fields: Partial<FormState>) => {
    if (readOnly || starting.current || remove.isPending) return
    const nextForm = { ...currentForm.current, ...fields }
    currentForm.current = nextForm
    setForm(nextForm)
    setTouched(true)
    setErrors((current) => {
      const next = { ...current }
      for (const key of Object.keys(fields)) delete next[key]
      return next
    })
  }

  const chooseProvider = (providerId: string) => {
    const provider = providers.find((item) => item.id === providerId)
    const model = provider?.models.find((item) => item.enabled && item.purpose !== 'utility')
    patch({
      providerId,
      modelId: model?.id ?? '',
      contextWindow: model?.contextWindows.at(-1)?.value ?? 0,
      reasoningEffort: model?.reasoningEfforts[0] ?? '',
    })
  }

  const chooseModel = (modelId: string) => {
    const model = models.find((item) => item.id === modelId)
    patch({
      modelId,
      contextWindow: model?.contextWindows.at(-1)?.value ?? 0,
      reasoningEffort: model?.reasoningEfforts[0] ?? '',
    })
  }

  const toggleTool = (name: string) => {
    const next = selectedTools.has(name)
      ? form.tools.filter((tool) => tool !== name)
      : [...form.tools, name]
    patch({ tools: next })
  }

  const setAllTools = (all: boolean) => {
    if (all) {
      customTools.current = currentForm.current.tools
      patch({ toolsAll: true, tools: [] })
    } else if (toolsReady) {
      patch({ toolsAll: false, tools: customTools.current ?? allToolNames })
    }
  }

  const setGroupTools = (names: string[], on: boolean) => {
    const next = new Set(form.tools)
    for (const name of names) {
      if (on) next.add(name)
      else next.delete(name)
    }
    patch({ tools: [...next] })
  }

  const patchStarterSet = (language: Locale, values: string[]) => {
    patch({ starters: { ...form.starters, [language]: values } })
  }

  const focusStarter = (index: number) => {
    requestAnimationFrame(() => {
      const next = starterList.current?.querySelectorAll('input')[index] ?? addStarter.current
      next?.focus()
    })
  }

  const selectLanguage = (language: Locale) => {
    setSelectedLanguage(language)
    if (language !== contentLocale) {
      setAddedLanguages((current) => current.includes(language) ? current : [...current, language])
    }
  }
  const hasLanguage = (language: Locale) => addedLanguages.includes(language) ||
    Boolean(form.name[language]?.trim() || form.description[language]?.trim() ||
      form.starters[language]?.some((starter) => starter.trim()))

  const revealError = (reported: Record<string, string>) => {
    const location = fieldLocations.find(({ field }) => reported[field])
    if (!location) return
    if (location.section === 'identity' || location.section === 'starters') selectLanguage(contentLocale)
    setActiveTab(location.section === 'tools' || location.section === 'settings' ? location.section : 'configuration')
    setFocusError(location)
  }

  const save = useMutation({
    mutationFn: (sent: FormState) => {
      const payload = payloadOf({ ...sent, defaultLocale: contentLocale })
      press(editingId ? 'agent.update' : 'agent.create')
      if (editingId) return api.updateAgent(editingId, { ...payload, expectedVersion: saveVersion.current })
      return api.createAgent({ ...payload, groupId: home })
    },
    onSuccess: (result, sent) => {
      const next = formOf(result.agent)
      const unchanged = signatureOf(currentForm.current) === signatureOf(sent)
      appliedAgent.current = { id: result.agent.id, version: result.agent.version }
      saveVersion.current = result.agent.version
      if (!agentId) setCreatedId(result.agent.id)
      queryClient.setQueryData(['agent', result.agent.id], { agent: result.agent })
      void queryClient.invalidateQueries({ queryKey: ['agents'] })
      if (unchanged) {
        customTools.current = undefined
        currentForm.current = next
        setForm(next)
      }
      setBaseline(signatureOf(next))
      setTouched(!unchanged)
      setConflict(false)
      setErrors({})
      push('success', t('agents.saved'), localizedText(result.agent.name, result.agent.defaultLocale, locale))
      onSaved(result.agent, !unchanged)
    },
    onError: (failure) => {
      if (failure instanceof ApiError) {
        if (failure.status === 409) {
          setConflict(true)
          void agentQuery.refetch()
        }
        const reported = fieldText(failure)
        setErrors(reported)
        revealError(reported)
        push('error', t('agents.saveFailed'), errorText(failure))
        return
      }
      push('error', t('agents.saveFailed'), errorText(failure))
    },
  })

  const start = useMutation({
    mutationFn: async () => {
      const result = await api.startAgentConversation(editingId!)
      return { id: result.conversation.id, groupId: result.conversation.groupId }
    },
    onError: (failure) => push('error', t('agents.startChat'), errorText(failure)),
    onSettled: () => { starting.current = false },
  })

  const remove = useMutation({
    mutationFn: () => api.deleteAgent(editingId!, agent?.version ?? 0),
    onSuccess: () => {
      queryClient.removeQueries({ queryKey: ['agent', editingId] })
      queryClient.invalidateQueries({ queryKey: ['agents'] })
      push('success', t('agents.deleted'), agent ? localizedText(agent.name, agent.defaultLocale, locale) : '')
      setDeleteOpen(false)
      onDeleted()
    },
    onError: (failure) => push('error', t('agents.delete'), errorText(failure)),
  })

  useEffect(() => {
    if (!focusError || !scrollArea.current) return
    const target = scrollArea.current.querySelector<HTMLElement>(`#ag-${focusError.section}`)
    if (!target) return
    const field = 'control' in focusError ? target.querySelector<HTMLElement>(`#${focusError.control}`) : null
    const focusTarget = field ?? target
    focusTarget.focus()
    setFocusError(undefined)
  }, [focusError])

  if (editingId && agentQuery.isPending) {
    return (
      <div className="ag-workspace wb-content-frame">
        <div className="wb-blank">
          <Spinner />
        </div>
      </div>
    )
  }

  if (editingId && !agent && agentQuery.isError) {
    const unavailable = agentQuery.error instanceof ApiError && [403, 404].includes(agentQuery.error.status)
    const title = <h1 className="wb-resource-title">{t('agents.title')}</h1>
    return <>
      {headSlot ? createPortal(title, headSlot) : title}
      <div className="ag-empty-main" role="alert">
        <EmptyState title={t(unavailable ? 'agents.notFound' : 'agents.loadFailed')}
          description={unavailable ? '' : errorText(agentQuery.error)}
          action={unavailable ? (!headSlot ? <Button size="sm" onClick={onBack}>{t('agents.backToList')}</Button> : undefined)
            : <Button size="sm" onClick={() => void agentQuery.refetch()}>{t('common.retry')}</Button>} />
      </div>
    </>
  }

  const headerName = localizedText(form.name, contentLocale, locale)
  const defaultNameMissing = !form.name[contentLocale]?.trim()
  const accessMeta = readOnly
    ? agent?.access === 'platform'
      ? t('agents.platformAgent')
      : agent?.ownerName ? t('agents.sharedBy', { name: agent.ownerName }) : t('agents.sharedTag')
    : ''
  const sections: { value: AgentTab; label: string }[] = [
    { value: 'configuration', label: t('agents.configuration') },
    { value: 'tools', label: t('agents.tools') },
    ...(showSettings ? [{ value: 'settings' as const, label: t('agents.settings') }] : []),
  ]

  const canUseModel = Boolean(currentProvider && currentModel && !contextUnavailable && !effortUnavailable)
  const canSave = !readOnly && canUseModel && !starting.current
  const beginConversation = () => {
    if (dirty || !canUseModel || starting.current || save.isPending || remove.isPending || conflict) return
    starting.current = true
    start.mutate(undefined, { onSuccess: ({ id, groupId }) => {
      void queryClient.invalidateQueries({ queryKey: ['conversations'] })
      onStartChat(id, groupId)
    } })
  }
  const saveForm = () => {
    if (!canSave || !dirty || save.isPending || remove.isPending || conflict) return
    if (defaultNameMissing) {
      revealError({ name: t('agents.defaultNameRequired') })
      return
    }
    if (tab !== 'configuration' || validateFields(scrollArea.current)) save.mutate(currentForm.current)
  }

  const panel = (value: AgentTab) => ({
    id: `${tabId}-panel-${value}`, role: 'tabpanel', 'aria-labelledby': `${tabId}-tab-${value}`, hidden: tab !== value,
  })

  const head = (
      <div className="ag-header">
        <h1 className="wb-resource-title" title={headerName}>{headerName.trim() || t('agents.new')}</h1>
        {readOnly ? <span className="ag-header-status" title={t('agents.readOnlyProfile')}>
          <EyeIcon size={15} aria-hidden="true" /><span className="wb-visually-hidden">{t('agents.readOnlyProfile')}</span>
        </span> : null}
        {dirty && !readOnly ? <span className="ag-header-status" data-dirty role="status" title={t('agents.unsaved')}>
          <span className="wb-visually-hidden">{t('agents.unsaved')}</span>
        </span> : null}
        <div className="ag-header-actions">
          {editingId && agent ? <Button
            variant={readOnly ? 'primary' : 'secondary'}
            size="sm"
            disabled={dirty || !canUseModel || save.isPending || remove.isPending || conflict}
            loading={start.isPending}
            icon={<WorkbenchIcon size={15} aria-hidden="true" />}
            aria-label={t('agents.startChat')}
            title={dirty ? t('agents.startChatHint') : t('agents.startChat')}
            onClick={beginConversation}
          >
            <span className="ag-start-label">{t('agents.startChat')}</span>
          </Button> : null}
          {!readOnly ? (
            <Button
              variant="primary"
              size="sm"
              loading={save.isPending}
              disabled={!dirty || !canSave || remove.isPending || conflict}
              onClick={saveForm}
            >
              {t('agents.save')}
            </Button>
          ) : null}
          {editingId && agent && !readOnly ? <Menu label={t('workbench.moreActions')}
            trigger={<IconButton label={t('workbench.moreActions')}><MoreIcon size={16} /></IconButton>}
            items={[{ label: t('agents.delete'), icon: <TrashIcon size={14} />, tone: 'danger',
              disabled: save.isPending || remove.isPending || start.isPending, onSelect: () => setDeleteOpen(true) }]} /> : null}
        </div>
      </div>
  )

  return (
    <>
      {headSlot ? createPortal(head, headSlot) : null}
      <div className="ag-workspace wb-content-frame">
        {headSlot ? null : head}

        <Tabs id={tabId} label={t('agents.sections')} className="ag-tabs" value={tab} items={sections} onChange={(next) => {
          setActiveTab(next)
          if (scrollArea.current) scrollArea.current.scrollTop = 0
        }} />

        <div className="ag-scroll" ref={scrollArea} inert={start.isPending} aria-busy={start.isPending || undefined}>
          <div className="ag-column">
            {agentQuery.isError ? <p role="alert">{errorText(agentQuery.error)} <Button onClick={() => void agentQuery.refetch()}>{t('docs.reload')}</Button></p> : null}
            {conflict ? <div className="ag-form-notice" role="alert">
              <span>{t('docs.conflict')}</span>
              <Button size="sm" disabled={save.isPending || remove.isPending} onClick={() => setReloadOpen(true)}>{t('docs.reload')}</Button>
            </div> : null}
            <div {...panel('configuration')} tabIndex={0}>
              <section id="ag-identity" className="ag-section" tabIndex={-1}>
                <LocalizedContent primary={contentLocale} defaultLocale={contentLocale} readOnly={readOnly}
                  errorLocale={errors.name || errors.description || errors.starters ? contentLocale : undefined}
                  selectedLanguage={selectedLanguage} onLanguageChange={selectLanguage} written={hasLanguage}
                  heading={<h2 className="ag-section-title">{t('agents.identity')}</h2>}
                  actions={<div className="ag-identity-actions">
                    {readOnly ? <span className="ag-current-icon" title={t('agents.icon')}><AgentGlyph icon={form.icon} size={18} /></span>
                      : <Menu label={t('agents.icon')} align="end"
                        trigger={<IconButton label={t('agents.icon')}><AgentGlyph icon={form.icon} size={18} /></IconButton>}
                        items={AGENT_ICONS.map((icon) => ({ label: t(`agents.icon.${icon}`), icon: <AgentGlyph icon={icon} size={16} />,
                          checked: form.icon === icon, onSelect: () => patch({ icon }) }))} />}
                  </div>}>
                  {(language) => {
                    const primary = language === contentLocale
                    const nameId = primary ? 'ag-name' : `ag-name-${language}`
                    const descriptionId = primary ? 'ag-description' : `ag-description-${language}`
                    const starters = form.starters[language] ?? []
                    return <>
                      <Field label={t('agents.name')} htmlFor={nameId} required={primary && !readOnly}
                        error={primary ? errors.name || (defaultNameMissing && touched ? t('agents.defaultNameRequired') : undefined) : undefined}>
                        <Input id={nameId} lang={language} value={form.name[language] ?? ''}
                          required={primary && !readOnly}
                          placeholder={(!primary ? localizedText(form.name, contentLocale, language).trim() : '') || t('agents.namePlaceholder')}
                          maxLength={80} spellCheck={false} readOnly={readOnly}
                          onChange={(event) => patch({ name: { ...form.name, [language]: event.target.value } })} />
                      </Field>
                      {!readOnly || form.description[language]?.trim() ? <Field label={t('agents.description')} htmlFor={descriptionId} error={primary ? errors.description : undefined}>
                        <Textarea id={descriptionId} lang={language} className="ag-description" rows={1} value={form.description[language] ?? ''} readOnly={readOnly} maxLength={500}
                          placeholder={(!primary ? localizedText(form.description, contentLocale, language).trim() : '') || t('agents.descriptionPlaceholder')}
                          onChange={(event) => patch({ description: { ...form.description, [language]: event.target.value } })} />
                      </Field> : null}
                      {!readOnly || starters.length > 0 ? <div id="ag-starters" className="ag-starters" tabIndex={-1}>
                        <div className="ag-starters-head">
                          <div className="heading-with-info">
                            <h3 className="ag-setting-name">{t('agents.starters')}</h3>
                            {!readOnly ? <InfoTip label={t('agents.starters')}>{t('contentLanguage.startersHint')}</InfoTip> : null}
                          </div>
                          {!readOnly && starters.length < MAX_STARTERS ? <IconButton ref={addStarter} type="button" label={t('agents.addStarter')}
                            onClick={() => {
                              patchStarterSet(language, [...starters, ''])
                              focusStarter(starters.length)
                            }}>
                            <PlusIcon size={16} />
                          </IconButton> : null}
                        </div>
                        {starters.length ? <div ref={starterList} className="ag-starter-list">
                          {starters.map((starter, index) => (
                            <div className="ag-starter" key={index}>
                              <Input lang={language} value={starter} placeholder={t('agents.starterPlaceholder')}
                                maxLength={200} readOnly={readOnly}
                                aria-label={`${t('agents.starters')} ${catalogs[language].name} ${index + 1}`}
                                onChange={(event) => patchStarterSet(language, starters.map((item, at) => at === index ? event.target.value : item))} />
                              {!readOnly ? <IconButton type="button" label={t('agents.removeStarter')}
                                onClick={() => {
                                  patchStarterSet(language, starters.filter((_, at) => at !== index))
                                  focusStarter(Math.min(index, starters.length - 2))
                                }}>
                                <CloseIcon size={14} />
                              </IconButton> : null}
                            </div>
                          ))}
                        </div> : null}
                        {errors.starters && primary ? <p className="field-error" role="alert">{errors.starters}</p> : null}
                      </div> : null}
                    </>
                  }}
                </LocalizedContent>
                {accessMeta || (actualHomeName && actualHomeName !== homeName) ? <p className="ag-section-status">{accessMeta || actualHomeName}</p> : null}
              </section>

              <section id="ag-instructions" className="ag-section">
                <header className="ag-section-head">
                  <h2 className="ag-section-title">{t('agents.instructions')}</h2>
                  <IconButton type="button" label={t('agents.expandInstructions')} onClick={() => setPromptExpanded(true)}>
                    <MaximizeIcon size={16} />
                  </IconButton>
                </header>
                <Field label={t('agents.instructions')} hideLabel htmlFor="ag-prompt" error={errors.systemPrompt}>
                  <Textarea
                    id="ag-prompt"
                    className="ag-textarea"
                    value={form.systemPrompt}
                    rows={6}
                    maxLength={MAX_PROMPT}
                    readOnly={readOnly}
                    placeholder={t('agents.instructionsPlaceholder')}
                    onChange={(event) => patch({ systemPrompt: event.target.value })}
                  />
                </Field>
                {!readOnly && form.systemPrompt.length >= MAX_PROMPT * 0.9 ? <p className="ag-counter">
                  {form.systemPrompt.length.toLocaleString(locale)} / {MAX_PROMPT.toLocaleString(locale)}
                </p> : null}
              </section>

              <section id="ag-model" className="ag-section">
                <header className="ag-section-head">
                  <h2 className="ag-section-title">{t('agents.model')}</h2>
                </header>

                {providersPending ? <div className="ag-tools-loading" role="status"><Spinner /></div> : null}
                {providersError ? <div role="alert" className="dialog-stack">
                  <p className="field-error">{providersError}</p>
                  <div><Button size="sm" onClick={onRetryProviders}>{t('common.retry')}</Button></div>
                </div> : null}
                {!providersPending && !providersError && !providerChoices.length
                  ? <p className="ag-note">{t('workbench.noModels')}</p> : null}
                {!providersPending && (providerChoices.length > 0 || Boolean(form.providerId)) ? (
                  <>
                    <div className="form-row">
                      <Field
                        label={t('agents.provider')}
                        htmlFor="ag-provider"
                        required={!readOnly}
                        error={errors.providerId || (form.providerId && !currentProvider && !providersError ? t('agents.providerUnavailable') : undefined)}
                      >
                        <Select
                          id="ag-provider"
                          required={!readOnly}
                          value={form.providerId}
                          disabled={readOnly || !providerChoices.length}
                          onChange={(event) => chooseProvider(event.target.value)}
                        >
                          {!selectableProvider ? <option value={form.providerId} disabled>
                            {savedProvider?.name ?? t('agents.chooseProvider')}
                          </option> : null}
                          {providerChoices.map((provider) => (
                            <option key={provider.id} value={provider.id}>
                              {provider.name}
                            </option>
                          ))}
                        </Select>
                      </Field>

                      <Field label={t('agents.modelId')} htmlFor="ag-model-id" required={!readOnly}
                        error={errors.modelId || (currentProvider && form.modelId && !currentModel ? t('agents.modelUnavailable') : undefined)}>
                        <Combobox
                          id="ag-model-id"
                          value={form.modelId}
                          disabled={readOnly || !models.length}
                          placeholder={savedModel?.displayName || form.modelId || t('agents.modelId')}
                          onChange={chooseModel}
                          options={models.map((model) => ({
                            value: model.id,
                            label: model.displayName || model.id,
                            keywords: model.id,
                          }))}
                        />
                      </Field>

                      {contextOptions.length > 0 ? (
                        <Field
                          label={t('agents.contextWindow')}
                          htmlFor="ag-context"
                          error={errors.contextWindow || (contextUnavailable ? t('agents.contextUnavailable') : undefined)}
                        >
                          <Select
                            id="ag-context"
                            value={String(form.contextWindow || contextOptions.at(-1)?.value || 0)}
                            disabled={readOnly}
                            onChange={(event) =>
                              patch({ contextWindow: Number(event.target.value) })
                            }
                          >
                            {contextUnavailable ? <option value={form.contextWindow} disabled>{form.contextWindow}</option> : null}
                            {contextOptions.map((option) => (
                              <option key={option.value} value={option.value}>
                                {option.label || option.value}
                              </option>
                            ))}
                          </Select>
                        </Field>
                      ) : null}

                      {effortOptions.length > 0 ? (
                        <Field
                          label={t('agents.reasoningEffort')}
                          htmlFor="ag-effort"
                          error={errors.reasoningEffort || (effortUnavailable ? t('agents.effortUnavailable') : undefined)}
                        >
                          <Select
                            id="ag-effort"
                            value={form.reasoningEffort || effortOptions[0] || ''}
                            disabled={readOnly}
                            onChange={(event) =>
                              patch({ reasoningEffort: event.target.value as ReasoningEffort })
                            }
                          >
                            {effortUnavailable ? <option value={form.reasoningEffort} disabled>{form.reasoningEffort}</option> : null}
                            {effortOptions.map((option) => (
                              <option key={option} value={option}>
                                {option}
                              </option>
                            ))}
                          </Select>
                        </Field>
                      ) : null}
                    </div>
                  </>
                ) : null}
                <div className="ag-switch-row configuration-runtime">
                  <div className="heading-with-info"><span className="ag-setting-name">{t('agents.asks')}</span>
                    <InfoTip label={t('agents.asks')}>{t('agents.asksHint')}</InfoTip></div>
                  <Toggle checked={form.asks} onChange={(checked) => patch({ asks: checked })}
                    label={t('agents.asks')} disabled={readOnly} />
                </div>
              </section>
            </div>

            <section {...panel('tools')} className="ag-section ag-tab-only" tabIndex={0}>
              <div id="ag-tools" tabIndex={-1}>
                <AgentSettingRow title={t('agents.toolsAll')} help={t('agents.toolsAllHint')}
                  action={<Toggle checked={form.toolsAll} onChange={setAllTools} label={t('agents.toolsAll')}
                    disabled={readOnly || (form.toolsAll && !toolsReady)} />} />
                {errors.tools ? <p className="field-error" role="alert">{errors.tools}</p> : null}
                {toolsQuery.isError ? <div className="ag-form-notice" role="alert">
                  <span>{errorText(toolsQuery.error)}</span>
                  <Button size="sm" onClick={() => void toolsQuery.refetch()}>{t('common.retry')}</Button>
                </div> : null}
                {toolsQuery.isPending ? <div className="ag-tools-loading" role="status"><Spinner /></div> : null}
                {toolsReady && (!form.toolsAll || allToolNames.length > 0) ? <AgentToolGroups groups={groups}
                  selected={form.toolsAll ? new Set(allToolNames) : selectedTools} readOnly={readOnly || form.toolsAll}
                  onToolChange={toggleTool} onGroupChange={setGroupTools} /> : null}
                {(form.externalTools.length > 0 || !readOnly) ? <div className="agent-external-tools">
                  <AgentSettingRow title={t('externalTools.agentTitle')} help={t('externalTools.agentHelp')} />
                  {errors.externalTools ? <p className="field-error" role="alert">{errors.externalTools}</p> : null}
                  {externalCatalog.isLoading ? <div className="ag-tools-loading" role="status"><Spinner /></div> : null}
                  {externalCatalog.isError ? <div className="ag-form-notice" role="alert"><span>{errorText(externalCatalog.error)}</span>
                    <Button size="sm" onClick={() => void externalCatalog.refetch()}>{t('common.retry')}</Button></div> : null}
                  {externalGroups.length || form.externalTools.length ? <AgentToolGroups external groups={externalGroups}
                    selected={new Set(form.externalTools)} readOnly={readOnly} onToolChange={(name) => patch({ externalTools:
                      form.externalTools.includes(name) ? form.externalTools.filter((tool) => tool !== name) : [...form.externalTools, name],
                    })} /> : externalCatalog.isSuccess ? <p className="agent-tool-empty">{t('externalTools.agentEmpty')}</p> : null}
                </div> : null}
              </div>
            </section>

            {showSettings ? <section {...panel('settings')} className="ag-section ag-tab-only" tabIndex={0}>
              <div id="ag-settings">
                {creating ? <p className="ag-note">{t('agents.settingsAfterCreate')}</p> : <>
                  {!readOnly ? <AgentSettingRow title={t('handbook.defaults')} summary={settingsSummary.handbook}
                    action={<IconButton type="button" label={t('handbook.defaults')}
                      disabled={save.isPending || remove.isPending} onClick={() => setHandbookOpen(true)}><ChevronRightIcon size={16} /></IconButton>} /> : null}
                  {showOutbound ? <AgentSettingRow title={t('integrations.outboundChannels')} summary={settingsSummary.channels}
                    action={<IconButton type="button" label={t('integrations.outboundChannels')}
                      title={t(canEditOutbound ? 'agents.configureOutbound' : 'integrations.viewChannels')}
                      onClick={() => setOutboundOpen(true)}><ChevronRightIcon size={16} /></IconButton>} /> : null}
                  {scopeGroup ? <AgentSettingRow title={t('agents.dataScope')}
                    help={t(agent?.customDataScope ? 'agents.dataScopeHint' : 'agents.dataScopeInheritHint')}
                    summary={agent?.customDataScope ? settingsSummary.scope || t('agents.dataScopeCustom') : t('agents.scopeInherited')}
                    notice={dirty && canConfigureScope ? t('agents.saveBeforeScope') : undefined}
                    action={canConfigureScope && agent ? <IconButton type="button" label={t('agents.dataScopeEdit')}
                      disabled={dirty || save.isPending || remove.isPending || conflict}
                      onClick={() => setScopeOpen(true)}><ChevronRightIcon size={16} /></IconButton> : undefined} /> : null}
                  {canConfigureMetrics ? <AgentSettingRow title={t('prometheus.patterns')} help={t('prometheus.agentPatternsHelp')} summary={settingsSummary.metrics}
                    action={<IconButton type="button" label={t('prometheus.configurePatterns')} onClick={() => setMetricPatternsOpen(true)}>
                      <ChevronRightIcon size={16} /></IconButton>} /> : null}
                  {!readOnly && agent ? <>
                    <AgentSettingRow title={t('agents.visibility')}
                      help={t(form.visibility === 'platform' ? 'agents.visibilityPlatformHint' : scopeGroup ? 'agents.visibilityTeamHint' : 'agents.visibilityPrivateHint')}
                      error={errors.visibility ? <p id="ag-visibility-error" className="field-error" role="alert">{errors.visibility}</p> : undefined}
                      action={<Select id="ag-visibility" aria-label={t('agents.visibility')} value={form.visibility}
                        invalid={Boolean(errors.visibility)} aria-describedby={errors.visibility ? 'ag-visibility-error' : undefined}
                        onChange={(event) => patch({ visibility: event.target.value as AgentVisibility })}>
                        <option value="private">{t(scopeGroup ? 'agents.visibilityTeam' : 'agents.visibilityPrivate')}</option>
                        <option value="platform">{t('agents.visibilityPlatform')}</option>
                      </Select>} />
                    <AgentSettingRow title={t('agents.grants')} help={t('agents.grantsHint')} summary={settingsSummary.grants}
                      action={<IconButton type="button" label={t('agents.manageSharing')} onClick={() => setShareOpen(true)}>
                        <ChevronRightIcon size={16} /></IconButton>} />
                  </> : null}
                </>}
              </div>
            </section> : null}
          </div>
        </div>

      {promptExpanded ? <Modal open size="xl" title={t('agents.instructions')} initialFocusRef={expandedPrompt} onClose={() => setPromptExpanded(false)}>
        <Field label={t('agents.instructions')} hideLabel htmlFor="ag-prompt-expanded" error={errors.systemPrompt}>
          <Textarea ref={expandedPrompt} id="ag-prompt-expanded" className="ag-textarea ag-prompt-editor" value={form.systemPrompt}
            maxLength={MAX_PROMPT} readOnly={readOnly} onChange={(event) => patch({ systemPrompt: event.target.value })} />
        </Field>
      </Modal> : null}
      {scopeOpen && canConfigureScope && agent ? <AgentDataScopeDialog agentId={agent.id} groupId={scopeGroup}
        onClose={() => setScopeOpen(false)} /> : null}
      {metricPatternsOpen && canConfigureMetrics && agent ? <AgentMetricPatternsDialog
        group={scopeGroup} agent={agent.id} close={() => setMetricPatternsOpen(false)} /> : null}
      {handbookOpen && !readOnly && agent ? <HandbookDefaultsDrawer target={{ type: 'agent', id: agent.id, home: agent.groupId ?? '' }}
        onClose={() => setHandbookOpen(false)} /> : null}
      {agent && showOutbound && (outboundOpen || outboundLinked) && <OutboundChannels
        owner={{ ownerId: agent.id, ownerType: 'agent', name: headerName }}
        onClose={() => {
          setOutboundOpen(false)
          if (outboundLinked) onCloseOutboundLink?.()
        }} />}

      <Modal
        open={deleteOpen}
        onClose={() => { if (!remove.isPending) setDeleteOpen(false) }}
        title={t('agents.deleteTitle')}
        description={t('agents.deleteDescription')}
        footer={
          <>
            <Button variant="secondary" disabled={remove.isPending} onClick={() => setDeleteOpen(false)}>
              {t('common.cancel')}
            </Button>
            <Button
              variant="danger"
              loading={remove.isPending}
              disabled={save.isPending}
              onClick={() => { if (!remove.isPending) remove.mutate() }}
            >
              {t('agents.delete')}
            </Button>
          </>
        }
      >
        <p className="ag-modal-name">
          {agent ? localizedText(agent.name, agent.defaultLocale, locale) : ''}
        </p>
        {remove.error ? <p role="alert">{errorText(remove.error)}</p> : null}
      </Modal>
      <Modal
        open={reloadOpen}
        onClose={() => { if (!agentQuery.isFetching) setReloadOpen(false) }}
        title={t('common.discardChangesTitle')}
        description={t('agents.unsavedDescription')}
        footer={<>
          <Button variant="secondary" disabled={agentQuery.isFetching} onClick={() => setReloadOpen(false)}>{t('common.cancel')}</Button>
          <Button variant="danger" loading={agentQuery.isFetching} disabled={save.isPending || remove.isPending} onClick={async () => {
            const fresh = await agentQuery.refetch()
            if (!fresh.data || fresh.isError) return
            applyAgent(fresh.data.agent)
            setReloadOpen(false)
          }}>{t('docs.reload')}</Button>
        </>}
      >{agentQuery.isError ? <p role="alert">{errorText(agentQuery.error)}</p> : null}</Modal>

      {editingId && agent && !readOnly ? (
        <ShareAgentDialog
          agent={agent}
          open={shareOpen}
          onClose={() => setShareOpen(false)}
        />
      ) : null}
      </div>
    </>
  )
}
