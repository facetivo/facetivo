import { useEffect, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Button,
  EmptyState,
  IconButton,
  Menu,
  Modal,
  Pagination,
  Spinner,
} from '@console/components/ui'
import { PlayIcon, PlusIcon, SearchIcon, TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import type { MessageKey } from '@console/i18n/locales'
import { adminApi as api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'
import type { DataSource } from '@console/types'
import { DataSourceDialog } from '../../components/datasource/DataSourceDialog'
import { DataSourceProbeResult } from '../../components/datasource/DataSourceProbeResult'
import '../../components/resource-list.css'

const PAGE_SIZE = 20

function sourceLocation(source: DataSource, t: ReturnType<typeof useI18n>['t']) {
  const { host, port, database } = source
  return database ? t('datasources.location', { host, port, database }) : t('datasources.locationAll', { host, port })
}

export function DataSourcesPage() {
  const navigate = useNavigate()
  const { t, errorText } = useI18n()
  const { can } = useAuth()
  const { push } = useToast()
  const queryClient = useQueryClient()

  const [params, setParams] = useSearchParams()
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
            <div className="search-box">
              <SearchIcon size={15} className="search-icon" />
              <input
                className="search-input"
                placeholder={t('datasources.searchPlaceholder')}
                value={search}
                onChange={(event) => setSearch(event.target.value)}
                aria-label={t('datasources.searchLabel')}
              />
            </div>
          </div>
          <div className="toolbar-actions">
            <Button
              variant="primary"
              icon={<PlusIcon size={15} />}
              disabled={!can('data:datasources:create')}
              onClick={() => setCreating(true)}
            >
              {t('datasources.new')}
            </Button>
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
                  <span className="admin-resource-identity">
                    <span className="access-row-name admin-resource-name" title={source.name}>{source.name}</span>
                    {source.slug !== source.name ? <code className="admin-resource-slug" title={source.slug}>{source.slug}</code> : null}
                  </span>
                  <span className="admin-resource-states">
                    {!source.enabled ? <span className="access-chip">{t('datasources.disabled')}</span> : null}
                    {source.restricted ? <span className="access-chip admin-resource-restricted">{t('datasources.restricted')}</span> : null}
                  </span>
                  <span className="access-row-meta admin-resource-kind">
                    {t(`dialect.${source.engine}` as MessageKey)}
                  </span>
                  <span className="access-row-meta admin-resource-endpoint" title={sourceLocation(source, t)}>{sourceLocation(source, t)}</span>
                  <span className="access-row-meta admin-resource-username" title={source.username}>{source.username}</span>
                </button>
                {can('data:datasources:query') ? (
                  <IconButton
                    label={`${t('datasources.sqlAction')} · ${source.name}`}
                    onClick={() => navigate(`/datasources/${encodeURIComponent(source.id)}/sql`, {
                      state: { dataSourceListSearch: params.toString() },
                    })}
                  >
                    <PlayIcon size={14} />
                  </IconButton>
                ) : null}
                {can('data:datasources:test') || can('data:datasources:delete') ? <Menu
                  label={t('datasources.actionsFor', { name: source.name })}
                  items={[
                    ...(can('data:datasources:test') ? [{ label: t('datasource.test'), onSelect: () => testSource(source) }] : []),
                    ...(can('data:datasources:delete') ? [{
                      label: t('common.delete'), icon: <TrashIcon size={14} />, tone: 'danger' as const,
                      onSelect: () => setDeleteTarget(source),
                    }] : []),
                  ]}
                /> : null}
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
        onDelete={(target) => {
          closeDialog()
          setDeleteTarget(target)
        }}
      /> : null}

      <Modal open={Boolean(testTarget)} onClose={() => setTestTarget(null)} title={t('datasource.test')}
        description={testTarget?.name} size="sm"
        footer={testTarget && !testMutation.isPending && (testMutation.isError || testMutation.data?.ok === false)
          ? <Button onClick={() => testSource(testTarget)}>{t('common.retry')}</Button> : undefined}>
        <DataSourceProbeResult pending={testMutation.isPending} probe={testMutation.data}
          error={testMutation.isError ? errorText(testMutation.error) : undefined} />
      </Modal>

      <Modal
        open={Boolean(deleteTarget)}
        onClose={() => setDeleteTarget(null)}
        title={t('datasources.deleteTitle')}
        description={deleteTarget?.name}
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
        <p className="modal-copy">{t('datasources.deleteBody')}</p>
      </Modal>
    </>
  )
}
