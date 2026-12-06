import { useState } from 'react'
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, Spinner } from '@console/components/ui'
import { SearchIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import { localizedText } from '@console/lib/text'
import { useToast } from '@console/state/toast'
import type { Agent, AgentGrant } from '@console/types'
import { useDirectoryQuery } from '../../paging'
import { PanelSearch } from '../../pages/shell/Pane'
import { ConfigurationDrawer } from '../ConfigurationDrawer'
import { agentGrantsQuery } from './agent-settings-queries'

interface Props {
  agent: Agent
  open: boolean
  onClose: () => void
}

const grantKey = (grant: AgentGrant) => `${grant.principalType}:${grant.principalId}`
type GrantChoice = AgentGrant & { username?: string }

export default function ShareAgentDialog({ agent, open, onClose }: Props) {
  return open ? <AgentGrants key={agent.id} agent={agent} onClose={onClose} /> : null
}

function AgentGrants({ agent, onClose }: Omit<Props, 'open'>) {
  const { t, errorText, locale } = useI18n()
  const { push } = useToast()
  const client = useQueryClient()
  const [draft, setDraft] = useState<GrantChoice[]>()
  const [search, setSearch] = useState('')
  const [onlySelected, setOnlySelected] = useState(false)
  const query = useDirectoryQuery(search)
  const grantsOptions = agentGrantsQuery(agent.id)
  const grants = useQuery(grantsOptions)
  const targets = useInfiniteQuery({
    queryKey: ['agent-share-targets', query], queryFn: ({ pageParam }) => api.agentShareTargets(query, pageParam),
    initialPageParam: 1, getNextPageParam: (lastPage) => lastPage.nextPage,
    enabled: grants.isSuccess && !onlySelected, staleTime: 10_000,
  })
  const saved = grants.data?.grants ?? []
  const current: GrantChoice[] = draft ?? saved
  const checked = new Set(current.map(grantKey))
  const dirty = current.length !== saved.length || saved.some((item) => !checked.has(grantKey(item)))
  const save = useMutation({
    mutationFn: () => api.setAgentGrants(agent.id, current.map(({ principalType, principalId }) => ({ principalType, principalId }))),
    onSuccess: (result) => {
      client.setQueryData(grantsOptions.queryKey, { grants: result.grants })
      void client.invalidateQueries({ queryKey: ['agents'] })
      push('success', t('agents.shareSaved'), localizedText(agent.name, agent.defaultLocale, locale))
      onClose()
    },
  })

  const term = search.trim().toLocaleLowerCase(locale)
  const selectedResults = current.filter((item) => {
    const name = item.name || item.principalId
    return name.toLocaleLowerCase(locale).includes(term) || item.username?.toLocaleLowerCase(locale).includes(term.replace(/^@/, ''))
  })
  const choices = new Map<string, GrantChoice>()
  if (!onlySelected) {
    for (const page of targets.data?.pages ?? []) {
      for (const user of page.users) {
        const item: GrantChoice = { principalType: 'user', principalId: user.id, name: user.name || user.username, username: user.username }
        choices.set(grantKey(item), item)
      }
      for (const group of page.groups) {
        const item: AgentGrant = { principalType: 'group', principalId: group.id, name: group.name }
        choices.set(grantKey(item), item)
      }
    }
  }
  for (const item of selectedResults) {
    const key = grantKey(item)
    if (!choices.has(key)) choices.set(key, item)
  }
  const ready = grants.isSuccess && (onlySelected || (query === search.trim() && !targets.isPending))
  const nextPageError = !onlySelected && targets.isFetchNextPageError
  const loadError = grants.error ?? (!onlySelected && !nextPageError ? targets.error : undefined)
  const toggle = (item: GrantChoice, enabled: boolean) => {
    if (save.isError) save.reset()
    setDraft(enabled ? [...current, item] : current.filter((grant) => grantKey(grant) !== grantKey(item)))
  }

  return <ConfigurationDrawer title={t('agents.shareDialogTitle')} help={t('agents.shareDialogDescription')}
    onClose={onClose} busy={save.isPending} dirty={dirty} canSave={dirty && grants.isSuccess}
    onSave={() => save.mutate()} saveLabel={t('agents.shareSave')}>
    <section className="wb-scope-picker" aria-label={t('agents.grants')}>
      <div className="wb-scope-tools">
        <PanelSearch value={search} onChange={setSearch} placeholder={t('agents.shareSearch')} icon={<SearchIcon size={15} />} />
        <Button type="button" size="sm" aria-pressed={onlySelected} onClick={() => setOnlySelected(!onlySelected)}>
          {t('spaces.dataAdmissionOnlySelected', { count: current.length })}
        </Button>
      </div>
      {!ready && !grants.isError ? <div className="wb-scope-state" role="status"><Spinner /></div> : null}
      {loadError ? <div role="alert" className="wb-scope-state">
        <p className="field-error">{errorText(loadError)}</p>
        <Button type="button" size="sm" onClick={() => void (grants.isError ? grants.refetch() : targets.refetch())}>{t('common.retry')}</Button>
      </div> : null}
      {ready && choices.size ? <ul className="wb-admission-choices" data-scroll-in-drawer="">
        {[...choices.values()].map((item) => <li key={grantKey(item)}>
          <label className="wb-checkbox">
            <input type="checkbox" disabled={save.isPending} checked={checked.has(grantKey(item))}
              onChange={(event) => toggle(item, event.target.checked)} />
            <span title={item.name || item.principalId}>{item.name || item.principalId}</span>
            <small title={item.username ? '@' + item.username : undefined}>
              {item.username ? '@' + item.username : t(item.principalType === 'user' ? 'agents.shareUsers' : 'agents.shareGroups')}
            </small>
          </label>
        </li>)}
      </ul> : null}
      {ready && !choices.size && !loadError ? <p className="field-hint" role="status">
        {t(onlySelected && !term ? 'agents.grantsEmpty' : 'agents.shareNoResults')}
      </p> : null}
      {ready && !onlySelected && targets.hasNextPage ? <div className="wb-scope-state">
        {nextPageError ? <p className="field-error" role="alert">{errorText(targets.error)}</p> : null}
        <Button type="button" size="sm" loading={targets.isFetchingNextPage} onClick={() => void targets.fetchNextPage()}>
          {t(nextPageError ? 'common.retry' : 'common.loadMore')}
        </Button>
      </div> : null}
      {save.error ? <p className="field-error" role="alert">{errorText(save.error)}</p> : null}
    </section>
  </ConfigurationDrawer>
}
