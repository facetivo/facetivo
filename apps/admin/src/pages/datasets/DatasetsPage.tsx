import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useSearchParams } from 'react-router-dom'
import {
  Button,
  DeleteTrigger,
  EmptyState,
  IconButton,
  Modal,
  Pagination,
} from '@console/components/ui'
import { AccessIcon, ChevronDownIcon, ChevronUpIcon, DownloadIcon, FolderPlusIcon, PencilIcon, TablePlusIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { resourceLabel } from '@console/lib/format'
import { datasetFileOf, download } from '@console/components/dataset/transfer/DatasetPort'
import { adminApi as api } from '@console/lib/api'
import { collectPages } from '@console/lib/pages'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'
import type { Dataset, DatasetDomain } from '@console/types'
import { DatasetDomainPicker } from '@console/components/dataset/domains/DatasetDomainPicker'
import { DatasetEditor } from '@console/components/dataset/editor/DatasetEditor'
import { ResourceCreate, ResourceIdentity, ResourceSearch } from '../../components/ResourceList'
import { DatasetDomainDialog } from './DatasetDomainDialog'
import { DatasetDomainAccessDialog } from './DatasetDomainAccessDialog'
import { AdminLoadError, AdminLoading } from '../../components/AdminQueryFeedback'
import './datasets.css'

const PAGE_SIZE = 20

function DomainDescription({ text }: { text: string }) {
  const { t } = useI18n()
  const id = useId()
  const body = useRef<HTMLSpanElement>(null)
  const [expanded, setExpanded] = useState(false)
  const [overflow, setOverflow] = useState(false)

  useLayoutEffect(() => {
    const element = body.current
    if (!element || expanded) return
    const measure = () => setOverflow(element.scrollHeight > element.clientHeight + 1)
    measure()
    const observer = typeof ResizeObserver === 'undefined' ? undefined : new ResizeObserver(measure)
    observer?.observe(element)
    return () => observer?.disconnect()
  }, [expanded, text])

  return (
    <div className="dataset-domain-description">
      <span ref={body} id={id} data-expanded={expanded}>{text}</span>
      {overflow ? (
        <IconButton label={expanded ? t('datasets.collapseDescription') : t('datasets.expandDescription')}
          aria-controls={id} aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
          {expanded ? <ChevronUpIcon size={16} /> : <ChevronDownIcon size={16} />}
        </IconButton>
      ) : null}
    </div>
  )
}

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
  const domains = domainQuery.data?.items ?? []
  const domain = domains.find((item) => item.id === domainId)
  const unresolvedDomain = Boolean(domainId && !domain)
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
      setEditTarget(null)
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
  // Empty domains still need to be selectable for editing and access management.
  const showDomainFilter = domains.length > 0 || Boolean(domainId)
  const showGroupNames = domainId === undefined && (domains.length > 0 || sections.some((section) => section.domainId))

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
      <div className="section admin-datasets">
        <div className="toolbar">
          <div className="toolbar-filters">
            <ResourceSearch label={t('datasets.searchLabel')} placeholder={t('datasets.searchPlaceholder')}
              value={search} onChange={setSearch} />
            {showDomainFilter ? (
              <div className="dataset-domain-filter" data-filtered={domainId !== undefined}>
                <DatasetDomainPicker variant="select" catalog={domainQuery.data} loading={domainQuery.isFetching}
                  selected={domainId} onSelect={selectDomain} />
                {domain && canUpdate ? <div className="dataset-domain-actions">
                  <IconButton label={t('datasets.domainAccess')} aria-haspopup="dialog" onClick={() => setAccessDomain(domain)}>
                    <AccessIcon size={16} />
                  </IconButton>
                  <IconButton label={t('datasets.domainEdit')} aria-haspopup="dialog" onClick={() => setDomainDialog(domain)}>
                    <PencilIcon size={16} />
                  </IconButton>
                </div> : null}
              </div>
            ) : null}
          </div>
          <div className="toolbar-actions">
            {canCreate ? <ResourceCreate label={t('datasets.domainNew')} onClick={() => setDomainDialog('new')}>
              <FolderPlusIcon size={18} />
            </ResourceCreate> : null}
            <ResourceCreate label={t('datasets.new')} disabled={!canCreate || unresolvedDomain} onClick={() => setCreating(true)}>
              <TablePlusIcon size={18} />
            </ResourceCreate>
          </div>
        </div>

        <div className="dataset-domain-layout">
          {domainQuery.isError ? <AdminLoadError error={domainQuery.error} retrying={domainQuery.isFetching}
            retry={() => void domainQuery.refetch()} /> : null}
          {domain && (domain.description || domain.kind === 'sharded' || domainSource) ? (
            <div className="dataset-domain-summary">
              {domain.description ? <DomainDescription key={domain.id} text={domain.description} /> : null}
              {domain.kind === 'sharded'
                ? <span className="muted">{t('datasets.domainKindSharded')} · {t('datasets.shardDomainQueryHint')}</span>
                : domainSource ? <span className="muted">{resourceLabel(domainSource)}</span> : null}
            </div>
          ) : null}
          {listQuery.isPending || (unresolvedDomain && domainQuery.isFetching) ? <AdminLoading /> : listQuery.isError ? (
            <AdminLoadError error={listQuery.error} retrying={listQuery.isFetching} retry={() => void listQuery.refetch()} />
          ) : unresolvedDomain && sections.length === 0 ? (
            <EmptyState title={t('datasets.emptyFilteredTitle')} description={t('datasets.changeDomain')} />
          ) : sections.length === 0 ? (
            <EmptyState
              title={debounced ? t('datasets.emptyFilteredTitle') : domain ? t('datasets.emptyDomain') : t('datasets.emptyTitle')}
              description={debounced ? t('datasets.emptyFilteredDescription') : t('datasets.emptyDescription')}
            />
          ) : (
            <div className="dataset-domain-groups">
              {sections.map((section) => (
                <section key={section.domainId}>
                  {showGroupNames ? <h2>{section.domainId ? section.domainName : t('datasets.standaloneDatasets')}</h2> : null}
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
                          hint={t('datasets.export')}
                          label={`${t('datasets.export')} ${resourceLabel(dataset)}`}
                          loading={exportMutation.isPending && exportMutation.variables === dataset.id}
                          disabled={exportMutation.isPending}
                          onClick={() => exportMutation.mutate(dataset.id)}
                        >
                          <DownloadIcon size={16} />
                        </IconButton>
                        {can('data:datasets:delete') ? (
                          <DeleteTrigger
                            label={`${t('common.delete')} ${resourceLabel(dataset)}`}
                            onClick={() => setDeleteTarget(dataset)}
                          />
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
        domains={domains}
        initialDomainId={domain?.id}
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
        onDelete={setDeleteTarget}
      />

      <Modal
        open={Boolean(deleteTarget)}
        busy={deleteMutation.isPending}
        onClose={() => setDeleteTarget(null)}
        size="sm"
        title={t('datasets.deleteTitle')}
        description={deleteTarget ? resourceLabel(deleteTarget) : undefined}
        footer={
          <>
            <Button variant="ghost" disabled={deleteMutation.isPending} onClick={() => setDeleteTarget(null)}>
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
