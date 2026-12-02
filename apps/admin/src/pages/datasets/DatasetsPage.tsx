import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Button,
  EmptyState,
  IconButton,
  Modal,
  Pagination,
  Spinner,
} from '@console/components/ui'
import { ArrowUpRightIcon, PlusIcon, SearchIcon, TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { datasetFileOf, download } from '@console/components/dataset/transfer/DatasetPort'
import { adminApi as api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'
import type { Dataset, DatasetDomain } from '@console/types'
import { DatasetEditor } from '@console/components/dataset/editor/DatasetEditor'
import { DatasetDomainPicker } from '@console/components/dataset/domains/DatasetDomainPicker'
import { DatasetDomainDialog } from './DatasetDomainDialog'
import { DatasetDomainAccessDialog } from './DatasetDomainAccessDialog'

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

  const [domainId, setDomainId] = useState<string>()
  const [domainDialog, setDomainDialog] = useState<DatasetDomain | 'new'>()
  const [accessDomain, setAccessDomain] = useState<DatasetDomain>()
  const domainQuery = useQuery({ queryKey: ['dataset-domains', 'admin'], queryFn: api.listDatasetDomains })
  const canCreate = can('data:datasets:create')
  const canUpdate = can('data:datasets:update')
  const domain = domainQuery.data?.items.find((item) => item.id === domainId)
  const [search, setSearch] = useState('')
  const [debounced, setDebounced] = useState('')
  const [page, setPage] = useState(1)
  const [deleteTarget, setDeleteTarget] = useState<Dataset | null>(null)

  const selectDomain = (id: string | undefined) => {
    setDomainId(id)
    setPage(1)
  }

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebounced(search.trim())
      setPage(1)
    }, 280)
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

  const sections = listQuery.data?.sections ?? []
  const total = listQuery.data?.total ?? 0

  // The connection picker needs the connections, under a key of its own so the rows it holds are
  // the whole list rather than the page the table next door is on.
  const sourceQuery = useQuery({
    queryKey: ['datasources', 'for-dataset'],
    queryFn: async () => {
      const first = await api.listDataSources({ pageSize: 100 })
      const items = [...first.items]
      for (let page = 2; (page - 1) * first.pageSize < first.total; page += 1) {
        const next = await api.listDataSources({ page, pageSize: first.pageSize })
        items.push(...next.items)
      }
      return items
    },
    staleTime: 30_000,
  })

  return (
    <>
      <div className="section">
        <div className="toolbar">
          <div className="toolbar-filters">
            <div className="search-box">
              <SearchIcon size={15} className="search-icon" />
              <input
                className="search-input"
                placeholder={t('datasets.searchPlaceholder')}
                value={search}
                onChange={(event) => setSearch(event.target.value)}
                aria-label={t('datasets.searchLabel')}
              />
            </div>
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

        <div className="dataset-domain-layout">
          <DatasetDomainPicker catalog={domainQuery.data} selected={domainId} onSelect={selectDomain} />
          <div className="dataset-domain-results">
            {domainQuery.isError ? <p className="field-error" role="alert">{errorText(domainQuery.error)}</p> : null}
            {domain ? (
              <div className="dataset-domain-heading">
                <div>
                  <h2>{domain.name}</h2>
                  {domain.description ? <p>{domain.description}</p> : null}
                  <p className="muted">{sourceQuery.data?.find((item) => item.id === domain.dataSourceId)?.name}</p>
                </div>
                {canUpdate ? <div className="toolbar-actions">
                  <Button onClick={() => setAccessDomain(domain)}>{t('datasets.domainAccess')}</Button>
                  <Button onClick={() => setDomainDialog(domain)}>{t('datasets.domainEdit')}</Button>
                </div> : null}
              </div>
            ) : null}
            {listQuery.isPending ? (
              <div className="panel-loading">
                <Spinner />
              </div>
            ) : listQuery.isError ? (
              <p className="field-error" role="alert">{errorText(listQuery.error)}</p>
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
                    <div className="dataset-admin-rows">
                      {section.items.map((dataset) => (
                        <div className="access-row access-row-clickable" key={dataset.id}>
                          <button
                            type="button"
                            className="access-row-main"
                            disabled={!canUpdate}
                            onClick={() => setEditTarget(dataset)}
                          >
                            <span className="dataset-row-identity">
                              <span className="dataset-row-name" title={dataset.name}>{dataset.name}</span>
                              {dataset.slug !== dataset.name ? <code className="dataset-row-slug" title={dataset.slug}>{dataset.slug}</code> : null}
                            </span>
                            <span className="dataset-admin-state">
                              {dataset.enabled ? null : (
                                <span className="access-chip">{t('datasets.disabled')}</span>
                              )}
                              {dataset.restricted ? (
                                <span className="access-chip">{t('datasets.tabAccess')}</span>
                              ) : null}
                            </span>
                            <span className="access-row-meta dataset-admin-kind">
                              {t(dataset.kind === 'virtual' ? 'datasets.kindVirtual' : dataset.kind === 'table' ? 'datasets.kindTable' : 'datasets.kindPhysical')}
                            </span>
                            <span className="access-row-meta dataset-admin-counts">
                              {dataset.columnCount} {t('datasets.columns')}
                              {' · '}
                              {dataset.measureCount} {t('datasets.measures')}
                            </span>
                          </button>
                          <IconButton
                            label={`${t('datasets.export')} ${dataset.name}`}
                            onClick={() => {
                              void api.dataset(dataset.id, { management: '1' }).then(({ dataset: full }) =>
                                download(datasetFileOf(full)),
                              )
                            }}
                          >
                            <ArrowUpRightIcon size={14} />
                          </IconButton>
                          {can('data:datasets:delete') ? (
                            <IconButton
                              label={`${t('common.delete')} ${dataset.name}`}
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
        title={deleteTarget?.name ?? ''}
        footer={
          <>
            <Button variant="ghost" onClick={() => setDeleteTarget(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              variant="primary"
              loading={deleteMutation.isPending}
              onClick={() => deleteTarget && deleteMutation.mutate(deleteTarget)}
            >
              {t('common.delete')}
            </Button>
          </>
        }
      >
        <p className="muted">{deleteTarget?.dataSourceName}</p>
      </Modal>
    </>
  )
}
