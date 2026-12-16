import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, DeleteTrigger, EmptyState, IconButton, Modal, Spinner } from '@console/components/ui'
import { PlayIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { adminApi } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import type { PrometheusConnection } from '@console/types'
import { ConnectionDialog } from './ConnectionDialog'
import { QueryDialog } from './QueryDialog'
import { ResourceCreate, ResourceIdentity, ResourceSearch } from '../../components/ResourceList'
import './prometheus.css'

type Dialog = { kind: 'connection'; source: PrometheusConnection | null; tab?: 'access' } |
  { kind: 'debug'; source: PrometheusConnection }

export function PrometheusPage() {
  const { t, errorText } = useI18n()
  const { can } = useAuth()
  const cache = useQueryClient()
  const [search, setSearch] = useState('')
  const [dialog, setDialog] = useState<Dialog | null>(null)
  const [deletion, setDeletion] = useState<PrometheusConnection | null>(null)

  const connections = useQuery({ queryKey: ['prometheus', 'connections'], queryFn: adminApi.prometheus.connections })
  const refresh = () => void cache.invalidateQueries({ queryKey: ['prometheus', 'connections'] })
  const remove = useMutation({
    mutationFn: (item: PrometheusConnection) => adminApi.prometheus.deleteConnection(item.id, item.version),
    onSuccess: () => {
      setDeletion(null)
      refresh()
    },
  })
  const mayEdit = can('data:datasources:update')
  const mayRun = can('data:datasources:query')
  const mayOpenConnection = mayEdit || can('data:datasources:test')
  const mayDelete = can('data:datasources:delete')
  const term = search.trim().toLocaleLowerCase()
  const items = (connections.data?.items ?? []).filter((item) => item.name.toLocaleLowerCase().includes(term))
  const close = () => setDialog(null)
  const saved = () => {
    refresh()
    close()
  }

  return (
    <div className="section" role="region" aria-label={t('nav.prometheus')}>
      <div className="toolbar">
        <div className="toolbar-filters">
          <ResourceSearch label={t('prometheus.search.connections')} value={search} onChange={setSearch} />
        </div>
        <div className="toolbar-actions">
          {can('data:datasources:create') ? <ResourceCreate label={t('prometheus.newConnection')}
            onClick={() => setDialog({ kind: 'connection', source: null })} /> : null}
        </div>
      </div>
      {connections.isPending ? <div className="panel-loading"><Spinner /></div> :
        connections.isError ? <p className="field-error" role="alert">
          {errorText(connections.error)} <Button size="sm" onClick={() => void connections.refetch()}>{t('common.retry')}</Button>
        </p> : !items.length ? <EmptyState title={t(term ? 'prometheus.noMatches' : 'prometheus.empty.connections')}
          description={t(term ? 'prometheus.noMatchesHint' : 'prometheus.emptyHint.connections')} /> :
          <div className="access-list admin-resource-list">
            {items.map((item) => {
              const content = <>
                <ResourceIdentity name={item.name} />
                <span className="access-row-meta admin-resource-kind">{t(`prometheus.auth.${item.auth.mode}`)}</span>
              </>
              const access = t(!item.restricted ? 'prometheus.openBadge' :
                item.allowPersonal || item.grants.length ? 'prometheus.restrictedBadge' : 'prometheus.adminOnly')
              return <div className="access-row access-row-clickable admin-resource-row" key={item.id}>
                {mayOpenConnection ? <button type="button" className="access-row-main"
                  onClick={() => setDialog({ kind: 'connection', source: item })}>{content}</button> :
                  <div className="access-row-main">{content}</div>}
                {mayEdit ? <button type="button" className="access-chip prometheus-access-action"
                  aria-label={t('prometheus.accessFor', { name: item.name, access })}
                  onClick={() => setDialog({ kind: 'connection', source: item, tab: 'access' })}>{access}</button>
                  : <span className="access-chip">{access}</span>}
                {mayRun ? <IconButton hint={t('prometheus.debug')} label={t('prometheus.debugFor', { name: item.name })}
                  onClick={() => setDialog({ kind: 'debug', source: item })}><PlayIcon size={16} /></IconButton> : null}
                {mayDelete ? <DeleteTrigger label={t('common.delete') + ' · ' + item.name} onClick={() => {
                  remove.reset()
                  setDeletion(item)
                }} /> : null}
              </div>
            })}
          </div>}
      {dialog?.kind === 'connection' ? <ConnectionDialog source={dialog.source} initialTab={dialog.tab} close={close} saved={saved} /> : null}
      {dialog?.kind === 'debug' ? <QueryDialog source={dialog.source} close={close} /> : null}
      {deletion ? <Modal open busy={remove.isPending} onClose={() => { if (!remove.isPending) setDeletion(null) }} size="sm"
        title={t('prometheus.deleteConnection')}
        footer={<>
          <Button variant="ghost" disabled={remove.isPending} onClick={() => setDeletion(null)}>{t('common.cancel')}</Button>
          <Button variant="danger" loading={remove.isPending} onClick={() => remove.mutate(deletion)}>{t('common.delete')}</Button>
        </>}>
        <p className="prometheus-delete-name">{deletion.name}</p>
        {remove.isError ? <p role="alert" className="field-error">{errorText(remove.error)}</p> : null}
      </Modal> : null}
    </div>
  )
}
