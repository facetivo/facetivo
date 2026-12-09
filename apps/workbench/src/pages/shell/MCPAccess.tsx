import { useId, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, Field, IconButton, Input, Modal, Spinner } from '@console/components/ui'
import { ChevronRightIcon, PencilIcon, TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { type MCPWorkspace, workbenchApi as api } from '@console/lib/api'
import { copyText } from '../../clipboard'
import { MCPGrantPermissions } from './MCPGrantPermissions'
import './mcp-management.css'

type Grants = Awaited<ReturnType<typeof api.mcpGrants.list>>

export function MCPAccess({ userId, onClose }: { userId: string, onClose: () => void }) {
  const { t, errorText, dateTime, locale } = useI18n()
  const cache = useQueryClient()
  const endpointId = useId()
  const grantsId = useId()
  const [copyState, setCopyState] = useState<'ready' | 'copied' | 'failed'>('ready')
  const [selected, setSelected] = useState<Grants['items'][number]>()
  const [editing, setEditing] = useState<Grants['items'][number]>()
  const queryKey = ['mcp-grants', userId]
  const grants = useQuery({ queryKey, queryFn: api.mcpGrants.list })
  const removeGrant = (id: string) => {
    cache.setQueryData<Grants>(queryKey, (current) => current && {
      ...current, items: current.items.filter((item) => item.id !== id),
    })
    void cache.invalidateQueries({ queryKey })
  }
  const updateGrant = (id: string, workspaces: MCPWorkspace[]) => {
    cache.setQueryData<Grants>(queryKey, (current) => current && {
      ...current, items: current.items.map((item) => item.id === id ? { ...item, workspaces } : item),
    })
    void cache.invalidateQueries({ queryKey })
    setEditing(undefined)
  }
  const revoke = useMutation({
    mutationFn: api.mcpGrants.revoke,
    onSuccess: (_, id) => {
      removeGrant(id)
      setSelected(undefined)
    },
  })
  const data = grants.data
  const labelFor = (item: Grants['items'][number]) => {
    const sameName = data?.items.filter(({ id, name }) => id !== item.id && name === item.name)
    if (!sameName?.length) return item.name
    const prefix = item.id.slice(0, 8)
    const suffix = sameName.some(({ id }) => id.startsWith(prefix)) ? item.id : prefix
    return `${item.name} · ${suffix}`
  }
  const names = new Intl.ListFormat(locale, { type: 'conjunction' })
  const scopeFor = (item: Grants['items'][number]) => names.format(item.workspaces.map(({ id, name }) => id === 'personal' ? t('spaces.personal') : name))
  const expirationFor = (item: Grants['items'][number]) => item.fixedExpiration
    ? <>{t('mcp.grantExpiresAt')} <time dateTime={item.expiresAt}>{dateTime(item.expiresAt)}</time></>
    : t('mcp.grantRenews')

  const cancelRevoke = () => { revoke.reset(); setSelected(undefined) }

  return <>
    <Modal open title={t('mcp.title')} size="lg" onClose={onClose}>
      {grants.isPending && <Spinner />}
      {grants.error && <div className="mcp-management-error" role="alert">
        <p className="field-error">{errorText(grants.error)}</p>
        <Button onClick={() => void grants.refetch()} disabled={grants.isFetching}>{t('common.retry')}</Button>
      </div>}
      {data && <div className="dialog-stack">
        <Field label={t('mcp.endpoint')} htmlFor={endpointId} hint={t('mcp.lifecycle')}>
          <div className="input-with-action mcp-endpoint">
            <Input id={endpointId} readOnly value={data.serverUrl} onFocus={(event) => event.currentTarget.select()} />
            <Button variant="ghost" size="sm" onClick={() => { void copyText(data.serverUrl).then((ok) => setCopyState(ok ? 'copied' : 'failed')) }}>
              {t(copyState === 'copied' ? 'shared.copied' : 'shared.copy')}
            </Button>
          </div>
          <span className="wb-visually-hidden" role="status">{copyState === 'copied' ? t('shared.copied') : ''}</span>
          {copyState === 'failed' && <p className="field-error" role="alert">{t('mcp.copyFailed')}</p>}
        </Field>
        <section aria-labelledby={grantsId} className="mcp-client-section">
          <h3 id={grantsId}>{t('mcp.grants')}</h3>
          {data.items.length > 0 ? <ul className="mcp-client-list" role="list">
            {data.items.map((item) => <li key={item.id}>
              <details>
                <summary>
                  <ChevronRightIcon size={14} aria-hidden="true" />
                  <strong>{labelFor(item)}</strong>
                  <span className="mcp-client-meta">
                    <span>{scopeFor(item)}</span>
                    <span>{expirationFor(item)}</span>
                  </span>
                </summary>
                <dl className="mcp-client-scopes">
                  <div className="mcp-grant-created">
                    <dt>{t('mcp.grantCreatedAt')}</dt>
                    <dd><time dateTime={item.createdAt}>{dateTime(item.createdAt)}</time></dd>
                  </div>
                  {item.workspaces.map((workspace) => <div key={workspace.id}>
                    <dt>{workspace.id === 'personal' ? t('spaces.personal') : workspace.name}</dt>
                    <dd><ul role="list">{workspace.tools.map((tool) => <li key={tool.name}><code>{tool.name}</code></li>)}</ul></dd>
                  </div>)}
                </dl>
              </details>
              <div className="mcp-client-actions">
                <IconButton label={t('mcp.editClientPermissions', { name: labelFor(item) })} onClick={(event) => {
                  event.currentTarget.focus()
                  setEditing(item)
                }}><PencilIcon size={15} /></IconButton>
                <IconButton label={t('mcp.revokeClient', { name: labelFor(item) })} onClick={() => setSelected(item)}>
                  <TrashIcon size={15} />
                </IconButton>
              </div>
            </li>)}
          </ul> : <p className="field-hint">{t('mcp.noGrants')}</p>}
        </section>
      </div>}
    </Modal>
    {editing && <MCPGrantPermissions key={editing.id} userId={userId} grantId={editing.id} clientName={labelFor(editing)}
      onClose={() => setEditing(undefined)} onMissing={() => { removeGrant(editing.id); setEditing(undefined) }}
      onSave={(workspaces) => updateGrant(editing.id, workspaces)} />}
    {selected && <Modal open size="sm" title={t('mcp.revoke')} busy={revoke.isPending}
      description={t('mcp.revokeConfirm', { name: labelFor(selected) })} onClose={cancelRevoke} footer={<>
        <Button variant="ghost" disabled={revoke.isPending} onClick={cancelRevoke}>{t('common.cancel')}</Button>
        <Button variant="danger" loading={revoke.isPending} onClick={() => revoke.mutate(selected.id)}>{t('mcp.revoke')}</Button>
      </>}>
      <p className="mcp-revoke-scope">{scopeFor(selected)}</p>
      <p className="mcp-revoke-scope">{expirationFor(selected)}</p>
      {revoke.error && <p className="field-error" role="alert">{errorText(revoke.error)}</p>}
    </Modal>}
  </>
}
