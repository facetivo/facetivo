import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useSearchParams } from 'react-router-dom'
import {
  Button,
  EmptyState,
  IconButton,
  Modal,
  Pagination,
  Spinner,
} from '@console/components/ui'
import { DownloadIcon, PlusIcon, TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { resourceLabel } from '@console/lib/format'
import { datasetFileOf, download } from '@console/components/dataset/transfer/DatasetPort'
import { adminApi as api } from '@console/lib/api'
import { collectPages } from '@console/lib/pages'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'
import type { Dataset, DatasetDomain } from '@console/types'
import { DatasetEditor } from '@console/components/dataset/editor/DatasetEditor'
import { DatasetDomainPicker } from '@console/components/dataset/domains/DatasetDomainPicker'
import { ResourceIdentity, ResourceSearch } from '../../components/ResourceList'
import { DatasetDomainDialog } from './DatasetDomainDialog'
import { DatasetDomainAccessDialog } from './DatasetDomainAccessDialog'
import { AdminLoadError, AdminLoading } from '../../components/AdminQueryFeedback'

const PAGE_SIZE = 20

/**
 * Manage published datasets and their business query domains.
 */
export function DatasetsPage() {
  const { t, errorText } = useI18n()
  const { can } = useAuth()
  const { push } = useToast()
  const queryClient = useQueryClient()
  const [creating, setCreating] = useState(false)
  const [editTarget, setEditTarget] = useState<Dataset | null>(null)

  const [params, setParams] = useSearchParams()
  const domainId = params.get('domain') ?? undefined
  const [domainDialog, setDomainDialog] = useState<DatasetDomain | 'new'>()
  const [accessDomain, setAccessDomain] = useState<DatasetDomain>()
  const domainQuery = useQuery({ queryKey: ['dataset-domains', 'admin'], queryFn: api.listDatasetDomains })
  const canCreate = can('data:datasets:create')
  const canUpdate = can('data:datasets:update')
  const domain = domainQuery.data?.items.find((item) => item.id === domainId)
  const search = params.get('q') ?? ''
  const [debounced, setDebounced] = useState(search.trim())
  const page = Math.max(1, Number.parseInt(params.get('page') ?? '', 10) || 1)
  const [deleteTarget, setDeleteTarget] = useState<Dataset | null>(null)

  const selectDomain = (id: string | undefined) => {
    const next = new URLSearchParams(params)
    if (id === undefined) next.delete('domain')
    else next.set('domain', id)
    next.delete('page')
    setParams(next)
  }
  const setSearch = (value: string) => {
    const next = new URLSearchParams(params)
    if (value.trim()) next.set('q', value)
    else next.delete('q')
    next.delete('page')
    setParams(next, { replace: true })
  }
  const setPage = (value: number) => {
    const next = new URLSearchParams(params)
    if (value > 1) next.set('page', String(value))
    else next.delete('page')
    setParams(next)
  }

  useEffect(() => {
    const timer = window.setTimeout(() => setDebounced(search.trim()), 280)
    return () => window.clearTimeout(timer)
  }, [search])

  const listQuery = useQuery({
    queryKey: ['datasets', 'catalog', { debounced, page, domainId }],
    queryFn: () => api.listDatasetCatalog({ q: debounced || undefined, domainId, page, pageSize: PAGE_SIZE }),
  })

  const deleteMutation = useMutation({
    mutationFn: (target: Dataset) => api.deleteDataset(target.id, target.version),
    onSuccess: (_data, target) => {
      push('success', t('datasets.deleted'), target.name)
      setDeleteTarget(null)
      queryClient.invalidateQueries({ queryKey: ['datasets'] })
      queryClient.invalidateQueries({ queryKey: ['dataset-domains'] })
    },
    onError: (err) => push('error', t('datasets.saveFailed'), errorText(err)),
  })
  const exportMutation = useMutation({
    mutationFn: async (datasetId: string) => {
      const { dataset } = await api.dataset(datasetId, { management: '1' })
      download(datasetFileOf(dataset))
    },
    onError: (error) => push('error', t('common.failed'), errorText(error)),
  })

  const sections = listQuery.data?.sections ?? []
  const total = listQuery.data?.total ?? 0

  // The connection picker needs the connections, under a key of its own so the rows it holds are
  // the whole list rather than the page the table next door is on.
  const sourceQuery = useQuery({
    queryKey: ['datasources', 'for-dataset'],
    queryFn: () => collectPages((page, pageSize) => api.listDataSources({ page, pageSize })),
    staleTime: 30_000,
  })

  const domainSource = sourceQuery.data?.find((source) => source.id === domain?.dataSourceId)

  return (
    <>
      <div className="section">
        <div className="toolbar">
          <div className="toolbar-filters">
            <ResourceSearch label={t('datasets.searchLabel')} placeholder={t('datasets.searchPlaceholder')}
              value={search} onChange={setSearch} />
          </div>
          <div className="toolbar-actions">
            {canCreate ? <Button onClick={() => setDomainDialog('new')}>{t('datasets.domainNew')}</Button> : null}
            <Button
              variant="primary"
              icon={<PlusIcon size={15} />}
              disabled={!canCreate}
              onClick={() => setCreating(true)}
            >
              {t('datasets.new')}
            </Button>
          </div>
        </div>

        <div className="dataset-domain-layout admin-datasets">
          <DatasetDomainPicker catalog={domainQuery.data} selected={domainId} onSelect={selectDomain} />
          <div className="dataset-domain-results">
            {domainQuery.isError ? <AdminLoadError error={domainQuery.error} retrying={domainQuery.isFetching}
              retry={() => void domainQuery.refetch()} /> : null}
            {domain ? (
              <div className="dataset-domain-heading">
                <div className="dataset-domain-summary">
                  <h2>{domain.name}</h2>
                  {domain.description ? <p>{domain.description}</p> : null}
                  {domain.kind === 'sharded'
                    ? <p className="muted">{t('datasets.domainKindSharded')} · {t('datasets.shardDomainQueryHint')}</p>
                    : domainSource ? <p className="muted">{resourceLabel(domainSource)}</p> : null}
                </div>
                {canUpdate ? <div className="dataset-domain-actions">
                  <Button onClick={() => setAccessDomain(domain)}>{t('datasets.domainAccess')}</Button>
                  <Button onClick={() => setDomainDialog(domain)}>{t('datasets.domainEdit')}</Button>
                </div> : null}
              </div>
            ) : null}
            {listQuery.isPending ? <AdminLoading /> : listQuery.isError ? (
              <AdminLoadError error={listQuery.error} retrying={listQuery.isFetching} retry={() => void listQuery.refetch()} />
            ) : sections.length === 0 ? (
              <EmptyState
                title={debounced ? t('datasets.emptyFilteredTitle') : t('datasets.emptyTitle')}
                description={debounced ? t('datasets.emptyFilteredDescription') : t('datasets.emptyDescription')}
              />
            ) : (
              <div className="dataset-domain-groups">
                {sections.map((section) => (
                  <section key={section.domainId}>
                    {domainId === undefined ? <h2 title={section.domainName}>{section.domainId ? section.domainName : t('datasets.standaloneDatasets')}</h2> : null}
                    <div className="access-list admin-resource-list dataset-admin-rows">
                      {section.items.map((dataset) => (
                        <div className="access-row access-row-clickable admin-resource-row" key={dataset.id}>
                          <button
                            type="button"
                            className="access-row-main"
                            disabled={!canUpdate}
                            onClick={() => setEditTarget(dataset)}
                          >
                            <ResourceIdentity name={dataset.name} slug={dataset.slug} />
                            <span className="admin-resource-states">
                              {dataset.enabled ? null : (
                                <span className="access-chip">{t('datasets.disabled')}</span>
                              )}
                              {dataset.restricted ? (
                                <span className="access-chip">{t('datasources.restricted')}</span>
                              ) : null}
                            </span>
                            <span className="access-row-meta admin-resource-kind">
                              {t(dataset.routed ? 'datasets.kindRouted' : dataset.kind === 'virtual' ? 'datasets.kindVirtual' : dataset.kind === 'table' ? 'datasets.kindTable' : 'datasets.kindPhysical')}
                            </span>
                          </button>
                          <IconButton
                            label={`${t('datasets.export')} ${resourceLabel(dataset)}`}
                            aria-busy={exportMutation.isPending && exportMutation.variables === dataset.id || undefined}
                            disabled={exportMutation.isPending}
                            onClick={() => exportMutation.mutate(dataset.id)}
                          >
                            {exportMutation.isPending && exportMutation.variables === dataset.id ? <Spinner size={14} /> : <DownloadIcon size={14} />}
                          </IconButton>
                          {can('data:datasets:delete') ? (
                            <IconButton
                              label={`${t('common.delete')} ${resourceLabel(dataset)}`}
                              onClick={() => setDeleteTarget(dataset)}
                            >
                              <TrashIcon size={14} />
                            </IconButton>
                          ) : null}
                        </div>
                      ))}
                    </div>
                  </section>
                ))}
              </div>
            )}
            {total > 0 ? (
              <Pagination page={page} pageSize={PAGE_SIZE} total={total} onPageChange={setPage} />
            ) : null}
          </div>
        </div>
      </div>

      {domainDialog ? <DatasetDomainDialog
        domain={domainDialog === 'new' ? undefined : domainDialog}
        sources={sourceQuery.data ?? []}
        onClose={() => setDomainDialog(undefined)}
        onSaved={(id) => {
          setDomainDialog(undefined)
          selectDomain(id)
          void queryClient.invalidateQueries({ queryKey: ['dataset-domains'] })
          void queryClient.invalidateQueries({ queryKey: ['datasets'] })
        }}
      /> : null}

      {accessDomain ? <DatasetDomainAccessDialog key={accessDomain.id} domain={accessDomain} onClose={() => setAccessDomain(undefined)} /> : null}

      <DatasetEditor
        open={creating || Boolean(editTarget)}
        canWrite={can('data:datasets:create') || can('data:datasets:update')}
        dataset={editTarget}
        domains={domainQuery.data?.items ?? []}
        initialDomainId={domainId || undefined}
        sources={sourceQuery.data ?? []}
        onClose={() => {
          setCreating(false)
          setEditTarget(null)
        }}
        onSaved={() => {
          setCreating(false)
          setEditTarget(null)
          queryClient.invalidateQueries({ queryKey: ['datasets'] })
          queryClient.invalidateQueries({ queryKey: ['dataset-domains'] })
        }}
        onDelete={(target) => {
          setCreating(false)
          setEditTarget(null)
          setDeleteTarget(target)
        }}
      />

      <Modal
        open={Boolean(deleteTarget)}
        onClose={() => setDeleteTarget(null)}
        size="sm"
        title={t('datasets.deleteTitle')}
        description={deleteTarget ? resourceLabel(deleteTarget) : undefined}
        footer={
          <>
            <Button variant="ghost" onClick={() => setDeleteTarget(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              variant="danger"
              loading={deleteMutation.isPending}
              onClick={() => deleteTarget && deleteMutation.mutate(deleteTarget)}
            >
              {t('common.delete')}
            </Button>
          </>
        }
      >
        <p className="modal-copy">{t('datasets.deleteWarning')}</p>
        {deleteTarget?.dataSourceName ? <p className="muted">{t('datasets.dataSource')} · {deleteTarget.dataSourceName}</p> : null}
      </Modal>
    </>
  )
}
