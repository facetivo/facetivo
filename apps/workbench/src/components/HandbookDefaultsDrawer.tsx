import { useId, useRef, useState } from 'react'
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { SearchIcon } from '@console/components/icons'
import { Button, Spinner, Tabs } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { ApiError, workbenchApi as api } from '@console/lib/api'
import type { AgentHandbookSettings, GroupHandbookSettings, HandbookDefaultEntry, HandbookDefaults, HandbookOverrides, Paginated } from '@console/types'
import { nextPage, useDirectoryQuery, useLoaded } from '../paging'
import { PanelSearch } from '../pages/shell/Pane'
import { ConfigurationDrawer } from './ConfigurationDrawer'
import { agentHandbookQuery } from './agents/agent-settings-queries'
import './handbook-defaults.css'

const categories = ['brief', 'playbook', 'guideline'] as const
type Category = typeof categories[number]
const categoryLabels = { brief: 'handbook.briefs', playbook: 'handbook.playbooks', guideline: 'handbook.guidelines' } as const
const emptyLabels = { brief: 'handbook.emptyBriefs', playbook: 'handbook.emptyPlaybooks', guideline: 'handbook.emptyGuidelines' } as const
type Target = { type: 'group' | 'agent'; id: string; home: string }
type Settings = GroupHandbookSettings | AgentHandbookSettings

const setMember = (ids: string[], id: string, include: boolean) => include
  ? ids.includes(id) ? ids : [...ids, id]
  : ids.filter((value) => value !== id)

function toggleGroup(draft: GroupHandbookSettings, kind: Category, id: string, include: boolean): GroupHandbookSettings {
  if (kind === 'playbook') return { ...draft, defaults: { ...draft.defaults, playbookId: include ? id : undefined } }
  const key = kind === 'brief' ? 'briefIds' : 'guidelineIds'
  return { ...draft, defaults: { ...draft.defaults, [key]: setMember(draft.defaults[key], id, include) } }
}

function toggleAgent(draft: AgentHandbookSettings, kind: Category, id: string, include: boolean): AgentHandbookSettings {
  const group = draft.groupDefaults
  const current = draft.overrides
  let overrides: HandbookOverrides
  if (kind === 'playbook') {
    overrides = { ...current,
      playbookMode: include ? group.playbookId === id ? 'inherit' : 'replace' : group.playbookId ? 'remove' : 'inherit',
      playbookId: include && group.playbookId !== id ? id : undefined,
    }
  } else {
    const fields = kind === 'brief'
      ? { base: 'briefIds', added: 'addedBriefIds', removed: 'removedBriefIds' } as const
      : { base: 'guidelineIds', added: 'addedGuidelineIds', removed: 'removedGuidelineIds' } as const
    const inherited = group[fields.base].includes(id)
    overrides = { ...current, [fields.added]: setMember(current[fields.added], id, include && !inherited),
      [fields.removed]: setMember(current[fields.removed], id, !include && inherited),
    }
  }
  return { ...draft, overrides }
}

function selection(settings: Settings, kind: Category, id: string) {
  if (!('overrides' in settings)) return { checked: selected(settings.defaults, kind, id) }
  const { groupDefaults, overrides } = settings
  const inherited = selected(groupDefaults, kind, id)
  if (kind === 'playbook') {
    if (overrides.playbookMode === 'inherit') return { checked: inherited, hint: inherited ? 'handbook.groupDefault' as const : undefined }
    const replacement = overrides.playbookMode === 'replace' && overrides.playbookId === id
    return { checked: replacement, hint: replacement ? 'handbook.agentAdded' as const : inherited ? 'handbook.agentExcluded' as const : undefined }
  }
  const added = (kind === 'brief' ? overrides.addedBriefIds : overrides.addedGuidelineIds).includes(id)
  const excluded = (kind === 'brief' ? overrides.removedBriefIds : overrides.removedGuidelineIds).includes(id)
  return { checked: added || inherited && !excluded,
    hint: excluded ? 'handbook.agentExcluded' as const : added ? 'handbook.agentAdded' as const : inherited ? 'handbook.groupDefault' as const : undefined }
}

function selected(defaults: HandbookDefaults, kind: Category, id: string) {
  if (kind === 'playbook') return defaults.playbookId === id
  return (kind === 'brief' ? defaults.briefIds : defaults.guidelineIds).includes(id)
}

function editableSignature(settings: Settings) {
  const fields = 'overrides' in settings ? settings.overrides : settings.defaults
  return JSON.stringify(Object.entries(fields).filter(([, value]) => value !== undefined)
    .sort(([first], [second]) => first.localeCompare(second))
    .map(([key, value]) => [key, Array.isArray(value) ? [...value].sort() : value]))
}

export function HandbookDefaultsDrawer({ target, onClose }: { target: Target; onClose: () => void }) {
  const { t, errorText, fieldText, locale } = useI18n()
  const client = useQueryClient()
  const agentOptions = agentHandbookQuery(target.id)
  const key = target.type === 'group' ? ['handbook-defaults', 'group', target.id] : agentOptions.queryKey
  const settings = useQuery({ queryKey: key, queryFn: (): Promise<Settings> => target.type === 'group'
    ? api.groupHandbookDefaults(target.id) : api.agentHandbookDefaults(target.id) })
  const [draft, setDraft] = useState<Settings>()
  const [localEntries, setLocalEntries] = useState<Map<string, HandbookDefaultEntry>>(() => new Map())
  const current = draft ?? settings.data
  const [category, setCategory] = useState<Category>('brief')
  const [search, setSearch] = useState('')
  const tabId = useId()
  const searchInput = useRef<HTMLInputElement>(null)
  const queryText = useDirectoryQuery(search, category)
  const searchLabel = t('handbook.search', { category: t(categoryLabels[category]) })

  const catalog = useInfiniteQuery({
    queryKey: [category === 'brief' ? 'briefs' : 'presets', target.home, 'handbook-defaults', category, queryText],
    queryFn: async ({ pageParam }): Promise<Paginated<HandbookDefaultEntry>> => {
      const query = { home: target.home, q: queryText, page: pageParam, pageSize: 30 }
      if (category === 'brief') {
        const page = await api.listBriefs({ ...query, published: true })
        return { ...page, items: page.items.map(({ id, title }) => ({ id, title, kind: category })) }
      }
      const page = await api.listPresets({ ...query, kind: category })
      return { ...page, items: page.items.filter((one) => one.enabled).map(({ id, title }) => ({ id, title, kind: category })) }
    },
    initialPageParam: 1, getNextPageParam: nextPage, enabled: Boolean(current),
  })
  const loaded = useLoaded(catalog.data)
  const configured = [...(current?.entries ?? []), ...localEntries.values()].filter((one) => one.kind === category)
  const listed = new Set(loaded.map((one) => one.id))
  const term = queryText.toLocaleLowerCase(locale)
  const matchingConfigured = configured.filter((one) => !listed.has(one.id) && one.title.toLocaleLowerCase(locale).includes(term))
  const options = [...new Map([...matchingConfigured, ...loaded].map((one) => [one.id, one])).values()]

  const save = useMutation({
    mutationFn: (current: Settings): Promise<Settings> => 'overrides' in current
      ? api.setAgentHandbookDefaults(target.id, current.overrides, current.version)
      : api.setGroupHandbookDefaults(target.id, current.defaults, current.version),
    onSuccess: (saved) => {
      client.setQueryData(key, saved)
      void client.invalidateQueries({ queryKey: ['handbook-defaults'] })
      void client.invalidateQueries({ queryKey: ['presets', 'installed'] })
      onClose()
    },
  })
  const conflict = save.error instanceof ApiError && save.error.status === 409
  const dirty = Boolean(draft && settings.data && editableSignature(draft) !== editableSignature(settings.data))
  const pending = catalog.isPending || queryText !== search.trim()
  const busy = save.isPending || settings.isFetching
  const help = target.type === 'group' ? 'handbook.groupDefaultsHint'
    : target.home ? 'handbook.agentDefaultsHint' : 'handbook.personalAgentDefaultsHint'
  const restorePlaybook = current && 'overrides' in current && current.overrides.playbookMode !== 'inherit' && target.home

  const toggle = (one: HandbookDefaultEntry, include: boolean) => {
    if (!current) return
    if (!conflict) save.reset()
    setLocalEntries((entries) => new Map(entries).set(one.id, one))
    setDraft('overrides' in current ? toggleAgent(current, category, one.id, include) : toggleGroup(current, category, one.id, include))
  }

  return <ConfigurationDrawer title={t('handbook.defaults')} help={t(help)} onClose={onClose}
    initialFocusRef={searchInput} busy={save.isPending} dirty={dirty} canSave={dirty && !conflict && !busy}
    onSave={() => { if (current) save.mutate(current) }}>
    {settings.isPending ? <div role="status"><Spinner /></div> : null}
    {settings.isError ? <div role="alert"><p className="field-error">{errorText(settings.error)}</p>
      <Button type="button" size="sm" onClick={() => void settings.refetch()}>{t('common.retry')}</Button>
    </div> : null}
    {current ? <section className="wb-scope-picker">
      <Tabs id={tabId} value={category} onChange={(next) => { setSearch(''); setCategory(next) }} label={t('handbook.sections')}
        items={categories.map((value) => ({ value, label: t(categoryLabels[value]) }))} />
      {categories.filter((one) => one !== category).map((one) => <div key={one} id={`${tabId}-panel-${one}`} hidden
        role="tabpanel" aria-labelledby={`${tabId}-tab-${one}`} />)}
      <div id={`${tabId}-panel-${category}`} role="tabpanel" aria-labelledby={`${tabId}-tab-${category}`} className="wb-scope-picker">
        <div className="wb-scope-tools">
          <PanelSearch value={search} onChange={setSearch} icon={<SearchIcon size={15} />} inputRef={searchInput}
            label={searchLabel} placeholder={searchLabel} />
        </div>
        {category === 'playbook' && restorePlaybook ? <div className="wb-handbook-defaults-actions">
          <Button type="button" size="sm" variant="ghost" disabled={busy} onClick={() => {
            if (!('overrides' in current)) return
            if (!conflict) save.reset()
            setDraft({ ...current, overrides: { ...current.overrides, playbookMode: 'inherit', playbookId: undefined } })
          }}>{t('handbook.restoreGroupPlaybook')}</Button>
        </div> : null}
        {pending ? <div className="wb-scope-state" role="status"><Spinner /></div> : null}
        {!pending && catalog.isError ? <div className="wb-scope-state" role="alert"><p className="field-error">{errorText(catalog.error)}</p>
          <Button type="button" size="sm" onClick={() => void catalog.refetch()}>{t('common.retry')}</Button>
        </div> : null}
        {!pending && !catalog.isError && !options.length && !catalog.hasNextPage ? <p className="wb-scope-state field-hint" role="status">
          {t(queryText ? 'common.nothingMatches' : emptyLabels[category])}
        </p> : null}
        {!pending && options.length ? <ul className="wb-admission-choices wb-handbook-default-choices" data-scroll-in-drawer={target.type === 'agent' || undefined}>
          {options.map((one) => {
            const { checked, hint } = selection(current, category, one.id)
            return <li key={one.id}><label className="wb-checkbox">
              <input type="checkbox" aria-label={one.title} aria-describedby={hint ? `${tabId}-${one.id}-status` : undefined}
                checked={checked} disabled={busy} onChange={(event) => toggle(one, event.target.checked)} />
              <span title={one.title}>{one.title}</span>
              {hint ? <small id={`${tabId}-${one.id}-status`}>{t(hint)}</small> : null}
            </label></li>
          })}
        </ul> : null}
        {!pending && !catalog.isError && catalog.hasNextPage ? <div className="wb-handbook-defaults-actions">
          <Button type="button" size="sm" loading={catalog.isFetchingNextPage} onClick={() => void catalog.fetchNextPage()}>{t('common.loadMore')}</Button>
        </div> : null}
      </div>
    </section> : null}
    {save.error ? <div role="alert"><p className="field-error">{Object.values(fieldText(save.error)).join(' ') || errorText(save.error)}</p>
      {conflict ? <Button type="button" size="sm" disabled={busy} onClick={async () => {
        if ((await settings.refetch()).isSuccess) { setDraft(undefined); setLocalEntries(new Map()); save.reset() }
      }}>{t('handbook.reloadDefaults')}</Button> : null}
    </div> : null}
  </ConfigurationDrawer>
}
