import { useEffect, useMemo, useRef, useState } from 'react'
import { useAuth } from '@console/state/auth'
import { useSpaceOrNull } from '../../state/space'
import { createPortal } from 'react-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Button,
  Combobox,
  Field,
  IconButton,
  InfoTip,
  Input,
  Modal,
  Select,
  Spinner,
  Toggle,
} from '@console/components/ui'
import {
  CheckIcon,
  ChevronDownIcon,
  CloseIcon,
  PlusIcon,
  TrashIcon,
} from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { useContentLanguage } from '@console/state/contentLanguage'
import { LocalizedContent } from '@console/components/LocalizedContent'
import { press } from '@console/lib/analytics'
import { catalogs, isLocale, type Locale } from '@console/i18n/locales'
import type { MessageKey } from '@console/i18n/locales'
import { ApiError, workbenchApi as api } from '@console/lib/api'
import { localizedText } from '@console/lib/text'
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
import { AgentDataScopeDialog } from './AgentDataScopeDialog'
import { AgentMetricPatternsDialog } from './AgentMetricPatternsDialog'
import { HandbookDefaultsDrawer } from '../HandbookDefaultsDrawer'
import ShareAgentDialog from './ShareAgentDialog'
import ToolGlyph from '../../pages/chat/thread/ToolGlyph'
import { OutboundChannels } from '../../pages/integrations/OutboundChannels'
import '../../pages/configuration.css'

const MAX_STARTERS = 4
const MAX_PROMPT = 32000

// The content languages are the interface languages: a language the editor cannot show is not a
// language an author can write. `locales` comes from the i18n catalog, which is the other half of
// the server's domain.ContentLocales list.

// The domains are a fixed vocabulary, so their headings can be translated; a tool's name and
// sentence cannot, because they belong to the domain that wrote the tool. This table is headings,
// not tool knowledge.
const DOMAIN_LABELS: Record<string, MessageKey> = {
  memory: 'agents.domain.memory',
  notes: 'agents.domain.notes',
  datasources: 'agents.domain.datasources',
  datasets: 'agents.domain.datasets',
  context: 'agents.domain.context',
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
  asks: boolean
  starters: StarterSets
  visibility: AgentVisibility
}

interface Props {
  agentId?: string
  providers: Provider[]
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
  home,
  homeName,
  onDirtyChange,
  onSaved,
  onDeleted,
  onStartChat,
  onBack,
  headSlot,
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
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [shareOpen, setShareOpen] = useState(false)
  const [scopeOpen, setScopeOpen] = useState(false)
  const [metricPatternsOpen, setMetricPatternsOpen] = useState(false)
  const [handbookOpen, setHandbookOpen] = useState(false)
  const [outboundOpen, setOutboundOpen] = useState(false)
  const [currentSection, setCurrentSection] = useState('identity')
  const scrollArea = useRef<HTMLDivElement>(null)
  const jumpDestination = useRef<number | null>(null)
  const interfaceLanguage = useRef(locale)
  interfaceLanguage.current = locale
  const currentForm = useRef(form)
  currentForm.current = form
  const appliedAgent = useRef<{ id: string; version: number } | null>(null)
  const saveVersion = useRef(0)
  const [reloadOpen, setReloadOpen] = useState(false)
  const [conflict, setConflict] = useState(false)
  // Which tool groups are folded. All open on arrival: the list is short enough to scan, and a
  // group that started closed is a capability somebody never learns exists.
  const [collapsedGroups, setCollapsedGroups] = useState<Record<string, boolean>>({})

  const applyAgent = (nextAgent: Agent) => {
    const next = formOf(nextAgent)
    appliedAgent.current = { id: nextAgent.id, version: nextAgent.version }
    saveVersion.current = nextAgent.version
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

  const currentProvider = providers.find((provider) => provider.id === form.providerId)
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
  const showOutbound = Boolean(agent && (agent.groupId ? agent.groupId === space?.homeKey : !readOnly && !space?.homeKey))
  const canEditOutbound = showOutbound && (!agent?.groupId || Boolean(space?.canManage))
  const canConfigureScope = Boolean(scopeGroup && scopeGroup === space?.homeKey && space.canEdit)
  const canConfigureMetrics = Boolean(agent && space && (scopeGroup ? canConfigureScope : !readOnly && space.personal))

  const dirty =
    creating ? touched : baseline !== null && signatureOf(form) !== baseline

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
    if (readOnly || remove.isPending) return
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
    // Turning the master switch off starts from everything rather than nothing: an author is more
    // often removing a few capabilities from the default than adding every one back by hand.
    patch({
      toolsAll: all,
      tools: all ? [] : form.tools.length > 0 ? form.tools : allToolNames,
    })
  }

  const setGroupTools = (names: string[], on: boolean) => {
    const next = new Set(form.tools)
    for (const name of names) {
      if (on) next.add(name)
      else next.delete(name)
    }
    patch({ tools: [...next] })
  }

  const toggleGroup = (provider: string) => {
    setCollapsedGroups((current) => ({ ...current, [provider]: !current[provider] }))
  }

  const patchStarterSet = (language: Locale, values: string[]) => {
    patch({ starters: { ...form.starters, [language]: values } })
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
        setErrors(fieldText(failure))
        push('error', t('agents.saveFailed'), failure.message)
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
    onSuccess: ({ id, groupId }) => {
      queryClient.invalidateQueries({ queryKey: ['conversations'] })
      onStartChat(id, groupId)
    },
    onError: (failure) => push('error', t('agents.startChat'), errorText(failure)),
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

  const jump = (section: string) => {
    const area = scrollArea.current
    const target = area?.querySelector<HTMLElement>(`#ag-${section}`)
    if (!area || !target) return
    if (target instanceof HTMLDetailsElement) target.open = true
    const margin = parseFloat(getComputedStyle(target).scrollMarginTop) || 0
    const offset = area.scrollTop + target.getBoundingClientRect().top - area.getBoundingClientRect().top - margin
    const top = Math.max(0, Math.min(offset, area.scrollHeight - area.clientHeight))
    setCurrentSection(section)
    jumpDestination.current = Math.abs(area.scrollTop - top) > 1 ? top : null
    area.scrollTo({ top, behavior: window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' })
  }

  const trackSection = (area: HTMLDivElement) => {
    if (jumpDestination.current !== null) return
    const nodes = Array.from(area.querySelectorAll<HTMLElement>('.ag-section[id]'))
    const atEnd = area.scrollTop > 0 && area.scrollTop + area.clientHeight >= area.scrollHeight - 1
    const readingLine = area.getBoundingClientRect().top + Math.min(area.clientHeight / 5, 80)
    const first = nodes[0]
    const current = atEnd ? nodes.at(-1) : nodes.reverse().find((node) => node.getBoundingClientRect().top <= readingLine) ?? first
    if (current) setCurrentSection(current.id.slice('ag-'.length))
  }

  if (editingId && agentQuery.isPending) {
    return (
      <div className="ag-workspace">
        <div className="wb-blank">
          <Spinner />
        </div>
      </div>
    )
  }

  if (editingId && !agent && agentQuery.isError) {
    return (
      <div className="ag-workspace ag-empty-main">
        <span className="ag-empty-glyph">
          <AgentGlyph icon="compass" size={26} />
        </span>
        <h1 className="ag-empty-title" role="alert">{errorText(agentQuery.error)}</h1>
        <Button variant="secondary" onClick={() => void agentQuery.refetch()}>{t('docs.reload')}</Button>
        <Button variant="secondary" onClick={onBack}>
          {t('agents.backToList')}
        </Button>
      </div>
    )
  }

  const providerName = currentProvider?.name ?? ''
  const modelName = currentModel?.displayName || currentModel?.id
  const headerName = localizedText(form.name, contentLocale, locale)
  const defaultNameMissing = !form.name[contentLocale]?.trim()
  const accessMeta = readOnly
    ? agent?.access === 'platform'
      ? t('agents.platformAgent')
      : agent?.ownerName ? t('agents.sharedBy', { name: agent.ownerName }) : t('agents.sharedTag')
    : ''
  const meta = [...new Set([accessMeta, providerName, modelName].filter(Boolean))].join(' · ')

  const sections = [
    { id: 'identity', label: t('agents.identity') },
    { id: 'model', label: t('agents.model') },
    { id: 'instructions', label: t('agents.instructions') },
    ...(!readOnly ? [{ id: 'handbook', label: t('handbook.defaults') }] : []),
    ...(showOutbound ? [{ id: 'outbound', label: t('integrations.outboundChannels') }] : []),
    { id: 'tools', label: t('agents.tools') },
    ...(scopeGroup ? [{ id: 'data-scope', label: t('agents.dataScope') }] : []),
    ...(canConfigureMetrics ? [{ id: 'metric-patterns', label: t('prometheus.patterns') }] : []),
    { id: 'starters', label: t('agents.starters') },
    ...(editingId && !readOnly ? [{ id: 'sharing', label: t('agents.share') }] : []),
    ...(editingId && !readOnly ? [{ id: 'advanced', label: t('agents.advanced') }] : []),
  ]

  const canSave =
    !readOnly &&
    !defaultNameMissing &&
    form.providerId !== '' &&
    form.modelId !== ''

  const head = (
      <header className="ag-header">
        <div className="ag-header-inner">
        <span className="ag-header-glyph">
          <AgentGlyph icon={form.icon} size={18} />
        </span>
        <div className="ag-header-text">
          <h1 className="wb-resource-title" title={headerName}>{headerName.trim() || t('agents.new')}</h1>
          {errors.name || meta ? <p className={`ag-header-meta${errors.name ? ' ag-header-error' : ''}`}>
            {errors.name || meta}
          </p> : null}
        </div>
        {readOnly ? <span className="ag-readonly">{t('agents.readOnly')}</span> : null}
        {dirty && !readOnly ? <span className="ag-dirty">{t('agents.unsaved')}</span> : null}
        {conflict && !readOnly ? <Button size="sm" variant="secondary" disabled={save.isPending || remove.isPending} onClick={() => setReloadOpen(true)}>{t('docs.reload')}</Button> : null}
        <div className="ag-header-actions">
          {editingId && agent ? <Button
            variant={readOnly ? 'primary' : 'secondary'}
            size="sm"
            disabled={dirty || start.isPending || save.isPending || remove.isPending}
            title={dirty ? t('agents.startChatHint') : undefined}
            onClick={() => start.mutate()}
          >
            {t('agents.startChat')}
          </Button> : null}
          {!readOnly ? (
            <Button
              variant="primary"
              size="sm"
              loading={save.isPending}
              disabled={!dirty || !canSave || remove.isPending || conflict}
              onClick={() => { if (!save.isPending) save.mutate(currentForm.current) }}
            >
              {t('agents.save')}
            </Button>
          ) : null}
        </div>
        </div>
      </header>
  )

  return (
    <>
      {headSlot ? createPortal(head, headSlot) : null}
      <div className={`ag-workspace${readOnly ? ' ag-workspace-readonly' : ''}`}>
        {headSlot ? null : head}

      <nav className="ag-toc" aria-label={t('agents.sections')}>
        <div className="ag-section-picker">
          <Select aria-label={t('agents.sections')} value={currentSection} onChange={(event) => jump(event.target.value)}>
            {sections.map((section) => <option key={section.id} value={section.id}>{section.label}</option>)}
          </Select>
        </div>
        <div className="ag-toc-inner">
          {sections.map((section) => (
            <a
              key={section.id}
              href={`#ag-${section.id}`}
              aria-current={currentSection === section.id ? 'location' : undefined}
              className="ag-toc-item"
              onClick={(event) => { event.preventDefault(); jump(section.id) }}
            >
              {section.label}
            </a>
          ))}
        </div>
      </nav>

      <div className="ag-scroll" ref={scrollArea}
        onScroll={(event) => trackSection(event.currentTarget)}
        onScrollEnd={(event) => {
          const destination = jumpDestination.current
          jumpDestination.current = null
          if (destination !== null && Math.abs(event.currentTarget.scrollTop - destination) > 1) trackSection(event.currentTarget)
        }}>
        <div className="ag-column">
          {agentQuery.isError ? <p role="alert">{errorText(agentQuery.error)} <Button onClick={() => void agentQuery.refetch()}>{t('docs.reload')}</Button></p> : null}
          {conflict ? <p role="alert">{t('docs.conflict')}</p> : null}
          <section id="ag-identity" className="ag-section">
            <header className="ag-section-head">
              <h2 className="ag-section-title">{t('agents.identity')}</h2>
              {editingId && actualHomeName ? <span className="configuration-inline-meta" title={actualHomeName}>{actualHomeName}</span> : null}
            </header>
            <LocalizedContent primary={contentLocale} defaultLocale={contentLocale} readOnly={readOnly}
              errorLocale={errors.name || errors.description ? contentLocale : undefined}
              written={(language) => Boolean(form.name[language]?.trim() || form.description[language]?.trim())}>
              {(language) => {
                const primary = language === contentLocale
                const nameId = primary ? 'ag-name' : `ag-name-${language}`
                const descriptionId = primary ? 'ag-description' : `ag-description-${language}`
                return <>
                  <Field label={t('agents.name')} htmlFor={nameId}
                    error={primary ? errors.name || (defaultNameMissing && touched ? t('agents.defaultNameRequired') : undefined) : undefined}>
                    <Input id={nameId} lang={language} value={form.name[language] ?? ''}
                      required={primary && !readOnly}
                      placeholder={(!primary ? localizedText(form.name, contentLocale, language).trim() : '') || t('agents.namePlaceholder')}
                      maxLength={80} spellCheck={false} readOnly={readOnly}
                      onChange={(event) => patch({ name: { ...form.name, [language]: event.target.value } })} />
                  </Field>
                  <Field label={t('agents.description')} htmlFor={descriptionId} error={primary ? errors.description : undefined}>
                    <Input id={descriptionId} lang={language} value={form.description[language] ?? ''} disabled={readOnly} maxLength={500}
                      placeholder={(!primary ? localizedText(form.description, contentLocale, language).trim() : '') || t('agents.descriptionPlaceholder')}
                      onChange={(event) => patch({ description: { ...form.description, [language]: event.target.value } })} />
                  </Field>
                </>
              }}
            </LocalizedContent>
            <Field label={t('agents.icon')}>
              <div className="ag-icon-row" role="radiogroup" aria-label={t('agents.icon')}>
                {AGENT_ICONS.map((icon) => (
                  <button
                    key={icon}
                    type="button"
                    role="radio"
                    aria-checked={form.icon === icon}
                    aria-label={icon}
                    className={`ag-icon-choice${form.icon === icon ? ' ag-icon-choice-on' : ''}`}
                    disabled={readOnly}
                    onClick={() => patch({ icon })}
                  >
                    <AgentGlyph icon={icon} size={16} />
                  </button>
                ))}
              </div>
            </Field>

          </section>

          <section id="ag-model" className="ag-section">
            <header className="ag-section-head">
              <h2 className="ag-section-title">{t('agents.model')}</h2>
            </header>

            {providerChoices.length === 0 ? (
              <p className="ag-note">{t('workbench.noModels')}</p>
            ) : (
              <>
                <div className="ag-grid">
                  <Field
                    label={t('agents.provider')}
                    htmlFor="ag-provider"
                    error={errors.providerId}
                  >
                    <Select
                      id="ag-provider"
                      required={!readOnly}
                      value={form.providerId}
                      disabled={readOnly}
                      invalid={Boolean(errors.providerId)}
                      onChange={(event) => chooseProvider(event.target.value)}
                    >
                      {providerChoices.map((provider) => (
                        <option key={provider.id} value={provider.id}>
                          {provider.name}
                        </option>
                      ))}
                    </Select>
                  </Field>

                  <Field label={t('agents.modelId')} htmlFor="ag-model-id" error={errors.modelId} required={!readOnly}>
                    <Combobox
                      id="ag-model-id"
                      value={form.modelId}
                      disabled={readOnly}
                      invalid={Boolean(errors.modelId)}
                      placeholder={t('agents.modelId')}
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
                      error={errors.contextWindow}
                    >
                      <Select
                        id="ag-context"
                        value={String(form.contextWindow)}
                        disabled={readOnly}
                        onChange={(event) =>
                          patch({ contextWindow: Number(event.target.value) })
                        }
                      >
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
                      error={errors.reasoningEffort}
                    >
                      <Select
                        id="ag-effort"
                        value={form.reasoningEffort}
                        disabled={readOnly}
                        onChange={(event) =>
                          patch({ reasoningEffort: event.target.value as ReasoningEffort })
                        }
                      >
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
            )}
            <div className="ag-switch-row configuration-runtime">
              <span className="ag-switch-title" title={t('agents.asksHint')}>{t('agents.asks')}</span>
              <Toggle checked={form.asks} onChange={(checked) => patch({ asks: checked })}
                label={t('agents.asks')} disabled={readOnly} />
            </div>
          </section>

          <section id="ag-instructions" className="ag-section">
            <header className="ag-section-head">
              <h2 className="ag-section-title">{t('agents.instructions')}</h2>
            </header>
            <textarea
              className="input ag-textarea"
              value={form.systemPrompt}
              rows={6}
              maxLength={MAX_PROMPT}
              readOnly={readOnly}
              placeholder={t('agents.instructionsPlaceholder')}
              aria-label={t('agents.instructions')}
              onChange={(event) => patch({ systemPrompt: event.target.value })}
            />
            {!readOnly && form.systemPrompt.length >= MAX_PROMPT * 0.9 ? <p className="ag-counter">
              {form.systemPrompt.length.toLocaleString(locale)} / {MAX_PROMPT.toLocaleString(locale)}
            </p> : null}
          </section>

          {!readOnly ? <section id="ag-handbook" className="ag-section">
            <div className="ag-switch-row">
              <div className="ag-switch-text">
                <h2 className="ag-section-title">{t('handbook.defaults')}</h2>
                {creating ? <p className="ag-switch-hint">{t('handbook.defaultsAfterCreate')}</p> : null}
              </div>
              {agent ? <Button type="button" size="sm" aria-label={t('handbook.defaults')}
                disabled={save.isPending || remove.isPending} onClick={() => setHandbookOpen(true)}>{t('handbook.configureDefaults')}</Button> : null}
            </div>
          </section> : null}

          {showOutbound && <section id="ag-outbound" className="ag-section">
            <div className="ag-switch-row">
              <h2 id="ag-outbound-title" className="ag-section-title">{t('integrations.outboundChannels')}</h2>
              <Button id="ag-outbound-edit" size="sm" aria-labelledby="ag-outbound-edit ag-outbound-title"
                onClick={() => setOutboundOpen(true)}>{t(canEditOutbound ? 'common.edit' : 'integrations.viewChannels')}</Button>
            </div>
          </section>}

          <details id="ag-tools" className="ag-section configuration-disclosure">
            <summary className="configuration-summary">
              <span>{t('agents.tools')}</span>
              <span className="configuration-inline-meta">{form.toolsAll ? t('agents.toolsAll') : `${form.tools.length} / ${allToolNames.length}`}</span>
              <ChevronDownIcon size={14} />
            </summary>

            <div className="ag-switch-row">
              <div className="ag-switch-text">
                <div className="heading-with-info">
                  <p className="ag-switch-title">{t('agents.toolsAll')}</p>
                  <InfoTip label={t('agents.toolsAll')}>{t('agents.toolsAllHint')}</InfoTip>
                </div>
                {!form.toolsAll ? <p className="ag-switch-hint">
                  {t('agents.toolsSelected', { count: form.tools.length, total: allToolNames.length })}
                </p> : null}
              </div>
              <Toggle
                checked={form.toolsAll}
                onChange={setAllTools}
                label={t('agents.toolsAll')}
                disabled={readOnly}
              />
            </div>
            {errors.tools ? <p className="field-error">{errors.tools}</p> : null}
            {toolsQuery.isError ? <p className="field-error" role="alert">{errorText(toolsQuery.error)} <Button onClick={() => void toolsQuery.refetch()}>{t('docs.reload')}</Button></p> : null}

            {!form.toolsAll ? (
              toolsQuery.isPending ? (
                <div className="ag-tools-loading">
                  <Spinner />
                </div>
              ) : (
                groups.map((group) => {
                  const names = group.items.map((tool) => tool.name)
                  const selectedCount = names.filter((name) => selectedTools.has(name)).length
                  const all = selectedCount === names.length
                  const partial = selectedCount > 0 && !all
                  const folded = Boolean(collapsedGroups[group.provider])
                  const label = DOMAIN_LABELS[group.provider]
                    ? t(DOMAIN_LABELS[group.provider])
                    : group.provider
                  return (
                    <div
                      key={group.provider}
                      className={`ag-tool-group${folded ? ' ag-tool-group-closed' : ''}`}
                    >
                      <div className="ag-tool-group-head">
                        <button
                          type="button"
                          role="checkbox"
                          aria-checked={all ? true : partial ? 'mixed' : false}
                          aria-label={label}
                          title={all ? t('agents.toolsClear') : t('agents.toolsSelectAll')}
                          className={`ag-group-check${all ? ' ag-group-check-on' : ''}${
                            partial ? ' ag-group-check-partial' : ''
                          }`}
                          disabled={readOnly}
                          onClick={() => setGroupTools(names, !all)}
                        >
                          {all ? (
                            <CheckIcon size={11} />
                          ) : partial ? (
                            <span className="ag-group-dash" />
                          ) : null}
                        </button>
                        <button
                          type="button"
                          className="ag-group-toggle"
                          aria-expanded={!folded}
                          onClick={() => toggleGroup(group.provider)}
                        >
                          <span className="ag-tool-group-title">{label}</span>
                          <span className="ag-tool-group-count">
                            {selectedCount}/{names.length}
                          </span>
                          <ChevronDownIcon
                            size={12}
                            className={`ag-group-chevron${folded ? ' ag-group-chevron-closed' : ''}`}
                          />
                        </button>
                      </div>
                      {!folded ? (
                        <div className="ag-tool-grid">
                          {group.items.map((tool) => {
                            const on = selectedTools.has(tool.name)
                            return (
                              <button
                                key={tool.name}
                                type="button"
                                role="switch"
                                aria-checked={on}
                                className={`ag-tool${on ? ' ag-tool-on' : ''}`}
                                disabled={readOnly}
                                onClick={() => toggleTool(tool.name)}
                              >
                                <span className="ag-tool-icon">
                                  <ToolGlyph name={tool.icon} />
                                </span>
                                <span className="ag-tool-body">
                                  <span className="ag-tool-name" title={tool.name}>{tool.name}</span>
                                  <span className="ag-tool-desc" title={tool.description}>{tool.description}</span>
                                </span>
                                <span className="ag-tool-check">
                                  {on ? <CheckIcon size={13} /> : null}
                                </span>
                              </button>
                            )
                          })}
                        </div>
                      ) : null}
                    </div>
                  )
                })
              )
            ) : null}
          </details>

          {scopeGroup ? <section id="ag-data-scope" className="ag-section">
            <header className="ag-section-head"><div className="heading-with-info">
              <h2 className="ag-section-title">{t('agents.dataScope')}</h2>
              <InfoTip label={t('agents.dataScope')}>{t(agent?.customDataScope ? 'agents.dataScopeHint' : 'agents.dataScopeInheritHint')}</InfoTip>
            </div></header>
            <div className="ag-switch-row">
              <div className="ag-switch-text">
                <p className="ag-switch-title">{t(agent?.customDataScope ? 'agents.dataScopeCustom' : 'agents.dataScopeInherit')}</p>
                {creating && canConfigureScope ? <p className="ag-switch-hint">{t('agents.dataScopeAfterCreate')}</p> : null}
              </div>
              {canConfigureScope && agent ? <Button size="sm" disabled={dirty || save.isPending || remove.isPending || conflict}
                onClick={() => setScopeOpen(true)}>{t('agents.dataScopeEdit')}</Button> : null}
            </div>
          </section> : null}

          {canConfigureMetrics ? <section id="ag-metric-patterns" className="ag-section">
            <header className="ag-section-head"><div className="heading-with-info">
              <h2 className="ag-section-title">{t('prometheus.patterns')}</h2>
              <InfoTip label={t('prometheus.patterns')}>{t('prometheus.agentPatternsHelp')}</InfoTip>
            </div></header>
            <div className="ag-switch-row">
              <Button size="sm" onClick={() => setMetricPatternsOpen(true)}>{t('prometheus.configurePatterns')}</Button>
            </div>
          </section> : null}

          <details id="ag-starters" className="ag-section configuration-disclosure">
            <summary className="configuration-summary">
              <span>{t('agents.starters')}</span>
              <span className="configuration-inline-meta">{form.starters[contentLocale]?.length ?? 0} / {MAX_STARTERS}</span>
              <ChevronDownIcon size={14} />
            </summary>
            <LocalizedContent primary={contentLocale} defaultLocale={contentLocale} readOnly={readOnly}
              errorLocale={errors.starters ? contentLocale : undefined}
              written={(language) => Boolean(form.starters[language]?.some((starter) => starter.trim()))}
              hint={t('contentLanguage.startersHint')}>
              {(language) => {
                const starters = form.starters[language] ?? []
                return <>
                  {starters.length ? <div className="ag-starter-list">
                    {starters.map((starter, index) => (
                      <div className="ag-starter" key={index}>
                        <Input lang={language} value={starter} placeholder={t('agents.starterPlaceholder')}
                          maxLength={200} disabled={readOnly}
                          aria-label={`${t('agents.starters')} ${catalogs[language].name} ${index + 1}`}
                          onChange={(event) => patchStarterSet(language, starters.map((item, at) =>
                            at === index ? event.target.value : item))} />
                        {!readOnly ? <IconButton label={t('agents.removeStarter')}
                          onClick={() => patchStarterSet(language, starters.filter((_, at) => at !== index))}>
                          <CloseIcon size={14} />
                        </IconButton> : null}
                      </div>
                    ))}
                  </div> : null}
                  {!readOnly && starters.length < MAX_STARTERS ? (
                    <Button variant="ghost" size="sm" icon={<PlusIcon size={13} />}
                      onClick={() => patchStarterSet(language, [...starters, ''])}>
                      {t('agents.addStarter')}
                    </Button>
                  ) : null}
                  {errors.starters && language === contentLocale ? <p className="field-error">{errors.starters}</p> : null}
                </>
              }}
            </LocalizedContent>
          </details>

          {editingId && agent && !readOnly ? (
            <details id="ag-sharing" className="ag-section configuration-disclosure">
              <summary className="configuration-summary">
                <span>{t('agents.share')}</span>
                <span className="configuration-inline-meta">{t(form.visibility === 'platform' ? 'agents.visibilityPlatform' : 'agents.visibilityPrivate')}</span>
                <ChevronDownIcon size={14} />
              </summary>
              <div className="ag-grid">
                <Field label={t('agents.visibility')} htmlFor="ag-visibility"
                  help={form.visibility === 'private' ? t('agents.visibilityPrivateHint') : undefined}
                  hint={form.visibility === 'platform' ? t('agents.visibilityPlatformHint') : undefined}>
                  <Select
                    id="ag-visibility"
                    value={form.visibility}
                    onChange={(event) =>
                      patch({ visibility: event.target.value as AgentVisibility })
                    }
                  >
                    <option value="private">{t('agents.visibilityPrivate')}</option>
                    <option value="platform">{t('agents.visibilityPlatform')}</option>
                  </Select>
                </Field>
              </div>
              <div className="ag-share-row">
                <div className="heading-with-info">
                  <p className="ag-switch-title">{t('agents.grants')}</p>
                  <InfoTip label={t('agents.grants')}>{t('agents.grantsHint')}</InfoTip>
                </div>
                <Button variant="secondary" size="sm" onClick={() => setShareOpen(true)}>
                  {t('agents.manageSharing')}
                </Button>
              </div>
            </details>
          ) : null}

          {editingId && agent && !readOnly ? <details id="ag-advanced" className="ag-section configuration-disclosure">
            <summary className="configuration-summary">
              <span>{t('agents.advanced')}</span><ChevronDownIcon size={14} />
            </summary>

            {editingId && agent && !readOnly ? (
              <div className="ag-danger">
                <div className="ag-switch-text">
                  <p className="ag-danger-title">{t('agents.delete')}</p>
                </div>
                <Button
                  variant="danger"
                  size="sm"
                  icon={<TrashIcon size={13} />}
                  disabled={save.isPending || remove.isPending}
                  onClick={() => setDeleteOpen(true)}
                >
                  {t('agents.delete')}
                </Button>
              </div>
            ) : null}
          </details> : null}
        </div>
      </div>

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
