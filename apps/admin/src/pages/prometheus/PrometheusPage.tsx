import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, EmptyState, IconButton, Menu, Modal, Spinner } from '@console/components/ui'
import { PlayIcon, PlusIcon, SearchIcon, TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { adminApi } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import type { PrometheusConnection } from '@console/types'
import { ConnectionDialog } from './ConnectionDialog'
import { QueryDialog } from './QueryDialog'
import '../../components/resource-list.css'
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
          <div className="search-box">
            <SearchIcon size={15} className="search-icon" />
            <input className="search-input" aria-label={t('prometheus.search.connections')}
              placeholder={t('prometheus.search.connections')} value={search} onChange={(e) => setSearch(e.target.value)} />
          </div>
        </div>
        <div className="toolbar-actions">
          {can('data:datasources:create') ? <Button variant="primary" icon={<PlusIcon size={15} />}
            onClick={() => setDialog({ kind: 'connection', source: null })}>{t('prometheus.newConnection')}</Button> : null}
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
                <span className="admin-resource-identity">
                  <span className="access-row-name admin-resource-name" title={item.name}>{item.name}</span>
                </span>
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
                {mayRun ? <IconButton label={t('prometheus.debugFor', { name: item.name })}
                  onClick={() => setDialog({ kind: 'debug', source: item })}><PlayIcon size={14} /></IconButton> : null}
                {mayDelete ? <Menu label={t('datasources.actionsFor', { name: item.name })} items={[
                  { label: t('common.delete'), tone: 'danger', icon: <TrashIcon size={14} />, onSelect: () => {
                    remove.reset()
                    setDeletion(item)
                  } },
                ]} /> : null}
              </div>
            })}
          </div>}
      {dialog?.kind === 'connection' ? <ConnectionDialog source={dialog.source} initialTab={dialog.tab} close={close} saved={saved} /> : null}
      {dialog?.kind === 'debug' ? <QueryDialog source={dialog.source} close={close} /> : null}
      {deletion ? <Modal open onClose={() => { if (!remove.isPending) setDeletion(null) }} size="sm"
        title={t('prometheus.deleteConnection')}
        footer={<>
          <Button disabled={remove.isPending} onClick={() => setDeletion(null)}>{t('common.cancel')}</Button>
          <Button variant="danger" disabled={remove.isPending} onClick={() => remove.mutate(deletion)}>{t('common.delete')}</Button>
        </>}>
        <p className="prometheus-delete-name">{deletion.name}</p>
        {remove.isError ? <p role="alert" className="field-error">{errorText(remove.error)}</p> : null}
      </Modal> : null}
    </div>
  )
}
