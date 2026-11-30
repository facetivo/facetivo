import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, IconButton, Input, Modal, Spinner } from '@console/components/ui'
import { CloseIcon, PlusIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import { localizedText } from '@console/lib/text'
import { useToast } from '@console/state/toast'
import type { Agent, AgentGrant } from '@console/types'

interface Props {
  agent: Agent
  open: boolean
  onClose: () => void
}

const grantKey = (grant: AgentGrant) => `${grant.principalType}:${grant.principalId}`

/**
 * The sharing dialog is about people and groups, not about the agent's fields. Visibility lives in
 * the editor's Sharing section because it is an agent column saved with the whole form; grants are
 * their own table and are written whole here, the way a page showing four names decides four names.
 */
export default function ShareAgentDialog({ agent, open, onClose }: Props) {
  const { t, errorText, locale } = useI18n()
  const { push } = useToast()
  const queryClient = useQueryClient()

  const [draft, setDraft] = useState<AgentGrant[]>([])
  const [loaded, setLoaded] = useState(false)
  const [search, setSearch] = useState('')
  const [query, setQuery] = useState('')

  const grantsQuery = useQuery({
    queryKey: ['agent-grants', agent.id],
    queryFn: () => api.listAgentGrants(agent.id),
    enabled: open,
    staleTime: 30_000,
    refetchOnWindowFocus: false,
  })

  const targetsQuery = useQuery({
    queryKey: ['agent-share-targets', query],
    queryFn: () => api.agentShareTargets(query),
    enabled: open && loaded,
    staleTime: 10_000,
  })

  useEffect(() => {
    if (!open) return
    setLoaded(false)
    setSearch('')
    setQuery('')
  }, [open, agent.id])

  useEffect(() => {
    if (!open || loaded || !grantsQuery.data) return
    setDraft(grantsQuery.data.grants)
    setLoaded(true)
  }, [open, loaded, grantsQuery.data])

  useEffect(() => {
    if (!open) return
    const timer = setTimeout(() => setQuery(search.trim()), 220)
    return () => clearTimeout(timer)
  }, [open, search])

  const has = (type: AgentGrant['principalType'], id: string) =>
    draft.some((grant) => grant.principalType === type && grant.principalId === id)

  const add = (grant: AgentGrant) => {
    if (has(grant.principalType, grant.principalId)) return
    setDraft((current) => [...current, grant])
  }

  const remove = (grant: AgentGrant) => {
    setDraft((current) => current.filter((item) => grantKey(item) !== grantKey(grant)))
  }

  const save = useMutation({
    mutationFn: () =>
      api.setAgentGrants(
        agent.id,
        draft.map(({ principalType, principalId }) => ({ principalType, principalId })),
      ),
    onSuccess: (result) => {
      queryClient.setQueryData(['agent-grants', agent.id], { grants: result.grants })
      queryClient.invalidateQueries({ queryKey: ['agents'] })
      push('success', t('agents.shareSaved'), localizedText(agent.name, agent.defaultLocale, locale))
      onClose()
    },
    onError: (failure) => push('error', t('agents.shareFailed'), errorText(failure)),
  })

  const users = (targetsQuery.data?.users ?? []).filter((user) => !has('user', user.id))
  const groups = (targetsQuery.data?.groups ?? []).filter((group) => !has('group', group.id))

  return (
    <Modal
      open={open}
      onClose={() => {
        if (!save.isPending) onClose()
      }}
      title={t('agents.shareDialogTitle')}
      description={t('agents.shareDialogDescription')}
      footer={
        <>
          <Button variant="secondary" onClick={onClose} disabled={save.isPending}>
            {t('common.cancel')}
          </Button>
          <Button
            variant="primary"
            loading={save.isPending}
            disabled={!loaded || grantsQuery.isError}
            onClick={() => { if (!save.isPending) save.mutate() }}
          >
            {t('agents.shareSave')}
          </Button>
        </>
      }
    >
      <div className="ag-share-dialog">
        {save.error ? <p role="alert">{errorText(save.error)}</p> : null}
        <div className="ag-share-current">
          <p className="ag-share-label">{t('agents.grants')}</p>
          {grantsQuery.isError ? (
            <p className="field-error" role="alert">{errorText(grantsQuery.error)} <Button onClick={() => void grantsQuery.refetch()}>{t('docs.reload')}</Button></p>
          ) : !loaded ? (
            <div className="ag-share-loading">
              <Spinner />
            </div>
          ) : draft.length === 0 ? (
            <p className="ag-note">{t('agents.grantsEmpty')}</p>
          ) : (
            <div className="ag-share-grants">
              {draft.map((grant) => (
                <div key={grantKey(grant)} className="ag-share-grant">
                  <span className="ag-share-grant-name">
                    {grant.name || grant.principalId}
                  </span>
                  <span className="ag-share-grant-type">
                    {grant.principalType === 'user'
                      ? t('agents.shareUsers')
                      : t('agents.shareGroups')}
                  </span>
                  <IconButton
                    label={t('agents.shareRemove')}
                    disabled={save.isPending}
                    onClick={() => remove(grant)}
                  >
                    <CloseIcon size={13} />
                  </IconButton>
                </div>
              ))}
            </div>
          )}
        </div>

        <div className="ag-share-search">
          <Input
            value={search}
            disabled={!loaded || save.isPending}
            placeholder={t('agents.shareSearch')}
            aria-label={t('agents.shareSearch')}
            onChange={(event) => setSearch(event.target.value)}
          />
        </div>

        {!loaded ? null : targetsQuery.isPending ? (
          <div className="ag-share-loading">
            <Spinner />
          </div>
        ) : targetsQuery.isError ? (
          <p className="field-error" role="alert">{errorText(targetsQuery.error)} <Button onClick={() => void targetsQuery.refetch()}>{t('docs.reload')}</Button></p>
        ) : users.length === 0 && groups.length === 0 ? (
          <p className="ag-note">{t('agents.shareNoResults')}</p>
        ) : (
          <div className="ag-share-results">
            {users.length > 0 ? (
              <div className="ag-share-group">
                <p className="ag-share-label">{t('agents.shareUsers')}</p>
                {users.map((user) => (
                  <button
                    key={user.id}
                    type="button"
                    className="ag-share-result"
                    disabled={save.isPending}
                    onClick={() =>
                      add({
                        principalType: 'user',
                        principalId: user.id,
                        name: user.name || user.username,
                      })
                    }
                  >
                    <span className="ag-share-result-main">
                      <span className="ag-share-result-name">
                        {user.name || user.username}
                      </span>
                      <span className="ag-share-result-meta">@{user.username}</span>
                    </span>
                    <PlusIcon size={14} />
                  </button>
                ))}
              </div>
            ) : null}
            {groups.length > 0 ? (
              <div className="ag-share-group">
                <p className="ag-share-label">{t('agents.shareGroups')}</p>
                {groups.map((group) => (
                  <button
                    key={group.id}
                    type="button"
                    className="ag-share-result"
                    disabled={save.isPending}
                    onClick={() =>
                      add({
                        principalType: 'group',
                        principalId: group.id,
                        name: group.name,
                      })
                    }
                  >
                    <span className="ag-share-result-main">
                      <span className="ag-share-result-name">{group.name}</span>
                    </span>
                    <PlusIcon size={14} />
                  </button>
                ))}
              </div>
            ) : null}
          </div>
        )}
      </div>
    </Modal>
  )
}
