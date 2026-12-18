import { useEffect, useRef, useState } from 'react'
import { useLocation, useSearchParams } from 'react-router-dom'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Button,
  DeleteTrigger,
  EmptyState,
  IconButton,
  Modal,
  Pagination,
  Spinner,
} from '@console/components/ui'
import { PulseIcon } from '@console/components/icons'
import { SQLWorkspaceLink } from '@console/components/sql/SQLWorkspaceLink'
import { useI18n } from '@console/i18n'
import { resourceLabel } from '@console/lib/format'
import type { MessageKey } from '@console/i18n/locales'
import { adminApi as api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'
import type { DataSource } from '@console/types'
import { DataSourceDialog } from '../../components/datasource/DataSourceDialog'
import { DataSourceProbeResult } from '../../components/datasource/DataSourceProbeResult'
import { ResourceCreate, ResourceIdentity, ResourceSearch } from '../../components/ResourceList'

const PAGE_SIZE = 20

export function DataSourcesPage() {
  const { t, errorText } = useI18n()
  const { can } = useAuth()
  const { push } = useToast()
  const queryClient = useQueryClient()

  const [params, setParams] = useSearchParams()
  const sqlSourceId = useLocation().state?.sqlSourceId
  const sqlLink = useRef<HTMLAnchorElement>(null)
  const search = params.get('q') ?? ''
  const page = Math.max(1, Number.parseInt(params.get('page') ?? '', 10) || 1)
  const [debounced, setDebounced] = useState(search.trim())
  const [creating, setCreating] = useState(false)
  const [editTarget, setEditTarget] = useState<DataSource | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<DataSource | null>(null)
  const [testTarget, setTestTarget] = useState<DataSource | null>(null)
  useEffect(() => {
    const timer = window.setTimeout(() => setDebounced(search.trim()), 280)
    return () => window.clearTimeout(timer)
  }, [search])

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

  const listQuery = useQuery({
    queryKey: ['datasources', { debounced, page }],
    queryFn: () => api.listDataSources({ q: debounced || undefined, page, pageSize: PAGE_SIZE }),
    placeholderData: keepPreviousData,
  })
  useEffect(() => {
    if (listQuery.isSuccess && document.activeElement === document.body) sqlLink.current?.focus()
  }, [sqlSourceId, listQuery.isSuccess])

  // The engine list is server-side knowledge: a dialect added there shows up
  // here without a console change.
  const dialectQuery = useQuery({
    queryKey: ['dialects'],
    queryFn: api.dialects,
    staleTime: 5 * 60_000,
  })

  const deleteMutation = useMutation({
    mutationFn: (target: DataSource) => api.deleteDataSource(target.id, target.version),
    onSuccess: (_data, target) => {
      push('success', t('datasources.deleted'), target.name)
      setDeleteTarget(null)
      setEditTarget(null)
      queryClient.invalidateQueries({ queryKey: ['datasources'] })
    },
    onError: (err) => push('error', t('datasources.saveFailed'), errorText(err)),
  })
  const testMutation = useMutation({ mutationFn: (source: DataSource) => api.testDataSource(source.id) })
  const testSource = (source: DataSource) => {
    setTestTarget(source)
    testMutation.mutate(source)
  }

  const sources = listQuery.data?.items ?? []
  const total = listQuery.data?.total ?? 0
  const dialects = dialectQuery.data?.items ?? []

  const closeDialog = () => {
    setCreating(false)
    setEditTarget(null)
  }

  return (
    <>
      <div className="section">
        <div className="toolbar">
          <div className="toolbar-filters">
            <ResourceSearch label={t('datasources.searchLabel')} placeholder={t('datasources.searchPlaceholder')}
              value={search} onChange={setSearch} />
          </div>
          <div className="toolbar-actions">
            <ResourceCreate label={t('datasources.new')}
              disabled={!can('data:datasources:create')}
              onClick={() => setCreating(true)} />
          </div>
        </div>

        {listQuery.isPending ? (
          <div className="panel-loading">
            <Spinner />
          </div>
        ) : listQuery.isError ? (
          <p className="field-error" role="alert">
            {errorText(listQuery.error)} <Button size="sm" onClick={() => void listQuery.refetch()}>{t('common.retry')}</Button>
          </p>
        ) : sources.length === 0 ? (
          <EmptyState
            title={debounced ? t('datasources.emptyFilteredTitle') : t('datasources.emptyTitle')}
            description={
              debounced
                ? t('datasources.emptyFilteredDescription')
                : t('datasources.emptyDescription')
            }
          />
        ) : (
          <div className="access-list admin-resource-list">
            {sources.map((source) => (
              <div
                className="access-row access-row-clickable admin-resource-row"
                key={source.id}
              >
                <button
                  type="button"
                  className="access-row-main"
                  disabled={!can('data:datasources:update')}
                  onClick={(event) => {
                    event.stopPropagation()
                    setEditTarget(source)
                  }}
                >
                  <ResourceIdentity name={source.name} slug={source.slug} />
                  <span className="admin-resource-states">
                    {!source.enabled ? <span className="access-chip">{t('datasources.disabled')}</span> : null}
                    {source.restricted ? <span className="access-chip admin-resource-restricted">{t('datasources.restricted')}</span> : null}
                  </span>
                  <span className="access-row-meta admin-resource-kind">
                    {t(`dialect.${source.engine}` as MessageKey)}
                  </span>
                </button>
                {can('data:datasources:query') ? (
                  <SQLWorkspaceLink
                    ref={sqlSourceId === source.id ? sqlLink : undefined}
                    hint={t('datasources.sqlAction')}
                    label={`${t('datasources.sqlAction')} · ${resourceLabel(source)}`}
                    to={`/datasources/${encodeURIComponent(source.id)}/sql`}
                    state={{ dataSourceListSearch: params.toString() }}
                  />
                ) : null}
                {can('data:datasources:test') ? (
                  <IconButton hint={t('datasource.test')} label={t('datasource.test') + ' · ' + resourceLabel(source)} onClick={() => testSource(source)}>
                    <PulseIcon size={16} />
                  </IconButton>
                ) : null}
                {can('data:datasources:delete') ? (
                  <DeleteTrigger label={t('common.delete') + ' · ' + resourceLabel(source)} onClick={() => setDeleteTarget(source)} />
                ) : null}
              </div>
            ))}
          </div>
        )}
        {total > 0 ? (
          <Pagination page={page} pageSize={PAGE_SIZE} total={total} onPageChange={setPage} />
        ) : null}
      </div>

      {creating || editTarget ? <DataSourceDialog
        source={editTarget}
        dialects={dialects}
        onClose={closeDialog}
        onSaved={() => {
          queryClient.invalidateQueries({ queryKey: ['datasources'] })
          closeDialog()
        }}
        onDelete={setDeleteTarget}
      /> : null}

      <Modal open={Boolean(testTarget)} onClose={() => setTestTarget(null)} title={t('datasource.test')}
        description={testTarget ? resourceLabel(testTarget) : undefined} size="sm"
        footer={testTarget && !testMutation.isPending && (testMutation.isError || testMutation.data?.ok === false)
          ? <Button onClick={() => testSource(testTarget)}>{t('common.retry')}</Button> : undefined}>
        <DataSourceProbeResult pending={testMutation.isPending} probe={testMutation.data}
          error={testMutation.isError ? errorText(testMutation.error) : undefined} />
      </Modal>

      <Modal
        open={Boolean(deleteTarget)}
        busy={deleteMutation.isPending}
        onClose={() => setDeleteTarget(null)}
        title={t('datasources.deleteTitle')}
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
        <p className="modal-copy">{t('datasources.deleteBody')}</p>
      </Modal>
    </>
  )
}
