import { useEffect, useMemo, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { Button, EmptyState, Field, Modal, Spinner, Tabs } from '@console/components/ui'
import type { Dataset } from '@console/types'
import { PlusIcon, SearchIcon } from '@console/components/icons'
import { DatasetEditor } from '@console/components/dataset/DatasetEditor'
import { useAuth } from '@console/state/auth'
import { PhoneMenuButton } from '../shell/Shell'

/**
 * The datasets this person may ask, laid out the way the console lays out the same catalogue: a
 * toolbar, a list of rows, and one row opened in a dialog to be looked at.
 *
 * The two tabs are about visibility rather than ownership: a dataset reaches a reader either as
 * themselves — one they made, one granted to them, one the platform opened to everybody — or through
 * a group they are in, filed there or granted there. The same row can be both, and is then in both.
 *
 * Read-only on purpose: this page is the catalogue, and a dataset is described where it is made — in
 * the console by an engineer, or in a run by whoever needs one.
 */
export function DatasetsPage() {
  const { t } = useI18n()
  const { user, can } = useAuth()
  const [filter, setFilter] = useState('')
  const [scope, setScope] = useState<'all' | 'mine' | 'group'>('all')
  const [openID, setOpenID] = useState<string | null>(null)
  const [pane, setPane] = useState<'about' | 'columns' | 'measures'>('about')
  // Describing a dataset happens here too: the catalogue is where a person notices one is missing.
  const [creating, setCreating] = useState(false)
  // The same dialog serves both: closed over the list it writes a new dataset, opened over a row it
  // writes that one. A reader without the capability gets the read-only view and no button to leave it.
  const [editing, setEditing] = useState<Dataset | null>(null)
  // Deleting is a second question: the editor's button only names what it would take away.
  const [deleting, setDeleting] = useState<Dataset | null>(null)

  const queryClient = useQueryClient()
  const sourcesQuery = useQuery({
    queryKey: ['datasources', 'for-dataset'],
    queryFn: () => api.listDataSources({ pageSize: 100 }),
    staleTime: 60_000,
  })
  const listQuery = useQuery({
    queryKey: ['datasets'],
    queryFn: () => api.listDatasets({ pageSize: 100 }),
  })
  // The reader's groups, by id: a dataset carries a group id and the row has to say the name.
  const groupsQuery = useQuery({
    queryKey: ['groups', 'mine'],
    queryFn: () => api.listGroups({ mine: '1', pageSize: 100 }),
    staleTime: 60_000,
  })
  const groups = groupsQuery.data?.items ?? []
  const spaceName = useMemo(() => {
    const byID = new Map(groups.map((group) => [group.id, group.name]))
    return (id?: string) => (id ? (byID.get(id) ?? '') : '')
  }, [groups])

  const datasets = useMemo(() => {
    const needle = filter.trim().toLowerCase()
    const all = listQuery.data?.items ?? []
    const inScope = all.filter((one) => {
      if (scope === 'mine') {
        return one.createdBy === user?.id || Boolean(one.grantedToMe) || !one.restricted
      }
      // A group sees it because it was granted to the group; being filed in one is filing, not access.
      if (scope === 'group') return Boolean(one.grantedToGroup)
      return true
    })
    if (!needle) return inScope
    return inScope.filter((one) =>
      [one.name, one.slug, one.table, one.dataSourceName]
        .filter((field): field is string => Boolean(field))
        .some((field) => field.toLowerCase().includes(needle)),
    )
  }, [listQuery.data, filter, scope, user?.id])

  const open = datasets.find((one) => one.id === openID) ?? null
  // Being able to ask a dataset is not being able to change it. What the reader may do is decided per
  // row and the same way the server decides it: a dataset made here in the workbench is its maker's,
  // and everything else — the platform's own, and anything granted to a person or a group — needs the
  // capability that governs the platform's catalogue. A grant is a read.
  const canManage = (one: Dataset) =>
    (one.origin === 'workbench' && one.createdBy === user?.id) || can('data:datasets:update')
  // How this one reached the reader, which is the question the row is read with. `origin` says where
  // it was described and is not the same thing: a dataset an engineer described for a group is still
  // the platform's, and one made in a chat is still its maker's.
  const reachOf = (one: Dataset) => {
    if (one.createdBy === user?.id) return 'mine' as const
    if (one.grantedToMe) return 'grantedToMe' as const
    if (one.grantedToGroup) return 'grantedToGroup' as const
    // Not restricted and not granted to anybody in particular: there is nothing to grant, because
    // anybody who may ask datasets at all may ask this one.
    return 'open' as const
  }
  const reachLabel = (one: Dataset) => t(`datasets.reach.${reachOf(one)}`)
  const managing = open ? canManage(open) : false
  // The list carries what a row needs; the dialog needs the columns, the measures and the bounds.
  const detailQuery = useQuery({
    queryKey: ['dataset', open?.id],
    queryFn: () => api.dataset(open!.id),
    enabled: Boolean(open),
  })
  const detail = detailQuery.data?.dataset ?? null

  // Opening a dataset is editing it, the way the console opens one: the dialog is the editor. The
  // read-only view below is the fallback for somebody who may look but not write, not a step every
  // reader has to click through.
  useEffect(() => {
    if (!managing || !openID || !detail || detail.id !== openID) return
    setEditing(detail)
    setOpenID(null)
  }, [managing, openID, detail])

  return (
    <main className="wb-main">
      <div className="content">
        <div className="toolbar">
          <PhoneMenuButton />
          <Tabs
            value={scope}
            onChange={setScope}
            label={t('datasets.scope')}
            items={[
              { value: 'all', label: t('datasets.scopeAll') },
              { value: 'mine', label: t('datasets.scopeMine') },
              { value: 'group', label: t('datasets.scopeGroup') },
            ]}
          />
          <div className="toolbar-filters">
            <div className="search-box">
            <SearchIcon size={14} className="search-icon" />
            <input
              className="search-input"
              value={filter}
              aria-label={t('datasets.searchLabel')}
              placeholder={t('datasets.searchPlaceholder')}
                onChange={(event) => setFilter(event.target.value)}
              />
            </div>
          </div>
          <div className="toolbar-actions">
            {/* A dataset made here is the maker's own, so making one is not a capability: the
                workbench axis is ownership, and the catalogue's `datasets:create` starts in the
                console. */}
            <Button
              variant="primary"
              icon={<PlusIcon size={14} />}
              onClick={() => setCreating(true)}
            >
              {t('datasets.new')}
            </Button>
          </div>
        </div>

        {listQuery.isPending ? (
          <div className="panel-loading">
            <Spinner />
          </div>
        ) : datasets.length === 0 ? (
          <EmptyState
            title={t(
              filter.trim() || scope !== 'all'
                ? 'datasets.emptyFiltered'
                : 'datasets.workbenchEmptyTitle',
            )}
            description={
              filter.trim() || scope !== 'all'
                ? t('datasets.emptyFilteredHint')
                : t('datasets.workbenchEmptyDescription')
            }
          />
        ) : (
          <div className="access-list">
            {datasets.map((dataset) => {
              const home = spaceName(dataset.groupId)
              return (
                <div className="access-row" key={dataset.id}>
                  <button
                    type="button"
                    className="access-row-main"
                    onClick={() => setOpenID(dataset.id)}
                  >
                    <span className="access-row-name">
                      {dataset.name}
                      <span className="access-chip">
                        {dataset.kind === 'virtual'
                          ? t('datasets.kindVirtual')
                          : t('datasets.kindPhysical')}
                      </span>
                      {dataset.restricted ? (
                        <span className="access-chip">{t('datasets.tabAccess')}</span>
                      ) : null}
                      {/* Two different questions, two chips: where the dataset lives (the platform's
                          catalogue, which can be granted on, or somebody's own) and how it reached
                          this reader. A platform dataset somebody described is still the platform's. */}
                      <span className="access-chip">
                        {dataset.origin === 'workbench'
                          ? t('datasets.originWorkbench')
                          : t('datasets.originAdmin')}
                      </span>
                      <span className="access-chip">{reachLabel(dataset)}</span>
                      {canManage(dataset) ? null : (
                        <span className="access-chip">{t('datasets.readOnly')}</span>
                      )}
                    </span>
                    <span className="access-row-meta">
                      {home ? `${home} · ` : ''}
                      {dataset.dataSourceName}
                      {' · '}
                      {dataset.columnCount} {t('datasets.columns')}
                      {' · '}
                      {dataset.measureCount} {t('datasets.measures')}
                    </span>
                  </button>
                  <span className="access-row-meta">{dataset.slug}</span>
                </div>
              )
            })}
          </div>
        )}
      </div>

      {/* The console opens a dataset in a dialog with its own tabs; this one is the same dialog
          with nothing to type into: the fields are the fields, the answers are the answers. */}
      <Modal
        open={Boolean(open) && !managing}
        onClose={() => setOpenID(null)}
        size="xl"
        title={open ? open.name : ''}
        description={
          open
            ? `${open.dataSourceName} · ${open.columnCount} ${t('datasets.columns')}`
            : undefined
        }
        footer={
          <>
            <span />
            <Button variant="ghost" onClick={() => setOpenID(null)}>
              {t('common.close')}
            </Button>
          </>
        }
      >
        {open ? (
          <div className="dialog-stack">
            <Tabs
              value={pane}
              onChange={setPane}
              label={t('datasets.tabs')}
              items={[
                { value: 'about', label: t('datasets.tabSource') },
                {
                  value: 'columns',
                  label: `${t('datasets.tabColumns')} (${open.columnCount})`,
                },
                {
                  value: 'measures',
                  label: `${t('datasets.tabMeasures')} (${open.measureCount})`,
                },
              ]}
            />

            {pane === 'about' ? (
              <div className="dataset-form">
                <div className="form-row">
                  <Field label={t('datasets.group')}>
                    <p>{spaceName(open.groupId) || t('datasets.groupOwn')}</p>
                  </Field>
                  <Field label={t('datasets.dataSource')}>
                    <p>{open.dataSourceName}</p>
                  </Field>
                </div>
                <div className="form-row">
                  <Field label={t('datasets.slug')}>
                    <p>{open.slug}</p>
                  </Field>
                  <Field label={t('datasets.origin')}>
                    <p>
                      {open.origin === 'workbench'
                        ? t('datasets.originWorkbench')
                        : t('datasets.originAdmin')}
                    </p>
                  </Field>
                </div>
                <div className="form-row">
                  <Field label={t('datasets.queryTimeout')}>
                    <p>{bound(open.queryTimeoutSeconds, 's')}</p>
                  </Field>
                  <Field label={t('datasets.answerTtl')}>
                    <p>{bound(open.answerTtlSeconds, 's')}</p>
                  </Field>
                </div>
                <div className="form-row">
                  <Field label={t('datasets.refresh')}>
                    <p>{bound(open.refreshSeconds, 's')}</p>
                  </Field>
                  <Field label={t('datasets.tabAccess')}>
                    <p>{open.restricted ? t('datasets.tabAccess') : t('datasets.publicHint')}</p>
                  </Field>
                </div>
                <Field label={t('datasets.description')}>
                  <p>{open.description || '—'}</p>
                </Field>
              </div>
            ) : null}

            {pane === 'columns' ? (
              <table className="table">
                <thead>
                  <tr>
                    <th>{t('datasets.columnName')}</th>
                    <th>{t('datasets.columnType')}</th>
                    <th>{t('datasets.columnRole')}</th>
                  </tr>
                </thead>
                <tbody>
                  {(detail?.columns ?? []).map((column) => (
                    <tr key={column.name}>
                      <td>{column.name}</td>
                      <td>{column.dataType}</td>
                      <td>
                        {[
                          column.dimension ? t('datasets.dimension') : '',
                          column.aggregatable ? t('datasets.aggregatable') : '',
                          column.temporal ? t('datasets.temporal') : '',
                        ]
                          .filter(Boolean)
                          .join(' · ')}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            ) : null}

            {pane === 'measures' ? (
              <table className="table">
                <thead>
                  <tr>
                    <th>{t('datasets.measureName')}</th>
                    <th>{t('datasets.measureExpression')}</th>
                  </tr>
                </thead>
                <tbody>
                  {(detail?.measures ?? []).map((measure) => (
                    <tr key={measure.name}>
                      <td>{measure.name}</td>
                      <td>{measure.expression}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            ) : null}
          </div>
        ) : null}
      </Modal>

      {/* The same dialog the console opens, with nothing read-only about it: describing a dataset is
          how one comes to exist, and the catalogue is where a person notices none exists. */}
      <DatasetEditor
        open={creating || Boolean(editing)}
        dataset={editing}
        sources={sourcesQuery.data?.items ?? []}
        onClose={() => {
          setCreating(false)
          setEditing(null)
        }}
        onSaved={() => {
          setCreating(false)
          setEditing(null)
          // Both the list and the record the dialog reads are stale now.
          void queryClient.invalidateQueries({ queryKey: ['datasets'] })
          void queryClient.invalidateQueries({ queryKey: ['dataset'] })
        }}
        onDelete={(target) => {
          setEditing(null)
          setDeleting(target)
        }}
      />

      {/* Deleting is a second question: the editor's button only names what it would take away. */}
      <Modal
        open={Boolean(deleting)}
        onClose={() => setDeleting(null)}
        size="sm"
        title={deleting ? deleting.name : ''}
        description={deleting?.dataSourceName}
        footer={
          <>
            <Button variant="ghost" onClick={() => setDeleting(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              variant="primary"
              className="btn-danger"
              onClick={() => {
                if (!deleting) return
                void api
                  .deleteDataset(deleting.id, deleting.version)
                  .then(() => {
                    setDeleting(null)
                    void queryClient.invalidateQueries({ queryKey: ['datasets'] })
                  })
                  .catch(() => setDeleting(null))
              }}
            >
              {t('common.delete')}
            </Button>
          </>
        }
      >
        <p className="muted">{t('datasets.deleteWarning')}</p>
      </Modal>
    </main>
  )
}

// A bound the dataset does not set is the platform's, and saying so is more honest than printing a
// number the dataset never chose.
const bound = (value: number | null | undefined, unit: string) =>
  value ? `${value} ${unit}` : '默认'
