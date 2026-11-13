import { useEffect, useMemo, useState } from 'react'
import { keepPreviousData, useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { press } from '@console/lib/analytics'
import { Button, EmptyState, Field, Modal, Select, Spinner, Tabs } from '@console/components/ui'
import type { Dataset } from '@console/types'
import { SearchIcon } from '@console/components/icons'
import { DatasetEditor } from '@console/components/dataset/DatasetEditor'
import LoadMore from '../../components/LoadMore'
import { nextPage, useLoaded } from '../../paging'
import { PageHead } from '../shell/Pane'
import { useSpace } from '../../state/space'

/** How many datasets arrive before the bottom of the catalogue asks for more. */
const PAGE_SIZE = 20

/**
 * The datasets this space may ask, laid out the way the console lays out the same catalogue: a
 * toolbar, a list of rows, and one row opened in a dialog to be looked at.
 *
 * Two lists, and the difference between them is who put the dataset here. One is this space's own
 * work — filed in it. The other is what reaches this space from outside: a group is handed a
 * dataset, or the platform opens one to everybody. Within a space that is the only distinction a
 * reader has to make, which is why the three-way ownership switch the page used to carry is gone.
 *
 * Creation and updates require their platform capabilities; readers keep read-only details.
 * Deletion follows independent own/delete rules, not edit access.
 */
export function DatasetsPage() {
  const { t } = useI18n()
  const space = useSpace()
  const [filter, setFilter] = useState('')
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
  // The catalogue is read by scrolling it. The word in its filter goes to the server with the page:
  // a search over the rows that happen to have arrived is a search that hides the rest.
  const [query, setQuery] = useState('')
  // Which datasource the catalogue is showing. The filter goes to the server with the page, for the
  // same reason the search does: a list read by scrolling cannot be filtered by what has arrived.
  const [sourceId, setSourceId] = useState('')
  useEffect(() => {
    const timer = window.setTimeout(() => setQuery(filter.trim()), 240)
    return () => window.clearTimeout(timer)
  }, [filter])
  const listQuery = useInfiniteQuery({
    queryKey: ['datasets', sourceId, query],
    queryFn: ({ pageParam }) =>
      api.listDatasets({
        q: query,
        dataSourceId: sourceId || undefined,
        page: pageParam,
        pageSize: PAGE_SIZE,
      }),
    initialPageParam: 1,
    getNextPageParam: nextPage,
    // Narrowing the list is not a new page: keeping what is on screen while the next answer arrives
    // is the difference between a list that filters and a list that blinks.
    placeholderData: keepPreviousData,
  })
  const loaded = useLoaded(listQuery.data)

  const homeKey = space.personal ? '' : space.key
  const nameOf = (id?: string | null) =>
    (id ? (space.groups.find((group) => group.id === id)?.name ?? '') : '')

  // Everything the reader may ask, split by how it got here. A dataset filed in this space is this
  // space's; one that is not is here because somebody shared it in.
  const { filed, shared } = useMemo(() => {
    const here = loaded.filter((one) => (one.groupId ?? '') === homeKey)
    const reaches = (one: Dataset) =>
      space.personal ? Boolean(one.grantedToMe) || !one.restricted : Boolean(one.grantedToGroup)
    return {
      filed: here,
      shared: loaded.filter((one) => (one.groupId ?? '') !== homeKey && reaches(one)),
    }
  }, [loaded, homeKey, space.personal])

  // A search and a datasource are the same kind of thing: a narrowing of the catalogue, so "nothing
  // matched" is said about both rather than about the search alone.
  const narrowed = query !== '' || sourceId !== ''

  const open = [...filed, ...shared].find((one) => one.id === openID) ?? null
  // Ownership does not bypass edit capabilities; deletion keeps the existing own/group/delete rules.
  // A dataset is declared in the console. The workbench reads it — listing, showing what it means
  // and asking it — so no capability makes an edit button appear here.
  const canEdit = false
  const canDelete = (_one: Dataset) => false
  const managing = Boolean(open) && canEdit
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

  // One dataset, one line, and the same fields in the same place on every line: a catalogue is read
  // by running the eye down a column, which a card with three pills in it does not allow. Only what
  // differs between rows is drawn — a table is a table, and read-only is what this whole page is, so
  // saying either on every row is noise that hides the one row that is not.
  const rows = (list: Dataset[]) => (
    <div className="wb-dataset-list">
      {list.map((dataset) => (
        <button
          type="button"
          className="wb-dataset-row"
          key={dataset.id}
          onClick={() => setOpenID(dataset.id)}
        >
          <span className="wb-dataset-name">
            {dataset.name}
            {dataset.kind === 'virtual' ? (
              <span className="wb-dataset-tag">{t('datasets.kindVirtual')}</span>
            ) : null}
            {dataset.restricted ? (
              <span className="wb-dataset-tag">{t('datasets.tabAccess')}</span>
            ) : null}
          </span>
          <span className="wb-dataset-source">{dataset.dataSourceName}</span>
          <span className="wb-dataset-count">
            {dataset.columnCount} {t('datasets.columns')}
          </span>
          <span className="wb-dataset-count">
            {dataset.measureCount} {t('datasets.measures')}
          </span>
        </button>
      ))}
    </div>
  )

  return (
    <main className="wb-main">
      <PageHead
        action={
          <div className="wb-band-tools">
            {/* One datasource is not a choice: the switch only appears when there is something to
                switch between. */}
            {(sourcesQuery.data?.items.length ?? 0) > 1 ? (
              <Select
                aria-label={t('datasets.dataSource')}
                value={sourceId}
                onChange={(event) => setSourceId(event.target.value)}
              >
                <option value="">{t('datasets.allSources')}</option>
                {(sourcesQuery.data?.items ?? []).map((one) => (
                  <option key={one.id} value={one.id}>
                    {one.name}
                  </option>
                ))}
              </Select>
            ) : null}
            <label className="wb-band-search">
              <SearchIcon size={14} />
              <input
                value={filter}
                aria-label={t('datasets.searchLabel')}
                placeholder={t('datasets.searchPlaceholder')}
                onChange={(event) => setFilter(event.target.value)}
              />
            </label>
          </div>
        }
      >
        <h1 className="wb-page-title">{t('nav.datasets')}</h1>
      </PageHead>

      <div className="wb-view">
        <div className="content">
        {listQuery.isPending ? (
          <div className="panel-loading">
            <Spinner />
          </div>
        ) : filed.length === 0 && shared.length === 0 ? (
          <EmptyState
            title={t(narrowed ? 'datasets.emptyFiltered' : 'datasets.workbenchEmptyTitle')}
            description={
              narrowed
                ? t('datasets.emptyFilteredHint')
                : t('datasets.workbenchEmptyDescription')
            }
          />
        ) : (
          <>
            {filed.length === 0 ? null : (
              <section className="wb-dataset-group">
                <h2 className="wb-dataset-group-title">{t('spaces.owned')}</h2>
                {rows(filed)}
              </section>
            )}
            {shared.length === 0 ? null : (
              <section className="wb-dataset-group">
                <h2 className="wb-dataset-group-title">{t('spaces.granted')}</h2>
                {rows(shared)}
              </section>
            )}
            {listQuery.hasNextPage ? (
              <LoadMore
                fetching={listQuery.isFetchingNextPage}
                onReach={() => void listQuery.fetchNextPage()}
              />
            ) : null}
          </>
        )}
      </div>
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
            {open && canDelete(open) ? (
              <Button
                variant="ghost"
                className="btn-danger-text"
                onClick={() => {
                  setOpenID(null)
                  setDeleting(open)
                }}
              >
                {t('common.delete')}
              </Button>
            ) : <span />}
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
                    <p>{nameOf(open.groupId) || t('datasets.groupOwn')}</p>
                  </Field>
                  <Field label={t('datasets.dataSource')}>
                    <p>{open.dataSourceName}</p>
                  </Field>
                </div>
                <div className="form-row">
                  <Field label={t('datasets.slug')}>
                    <p>{open.slug}</p>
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

      {/* Pass write and independent delete access explicitly; other readers keep read-only details. */}
      <DatasetEditor
        open={creating || Boolean(editing)}
        dataset={editing}
        canWrite={false}
        canDelete={false}
        sources={sourcesQuery.data?.items ?? []}
        home={homeKey}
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
          if (!canDelete(target)) return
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
              disabled={!deleting || !canDelete(deleting)}
              onClick={() => {
                if (!deleting || !canDelete(deleting)) return
                press('dataset.delete')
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
  value ? `${value} ${unit}` : 'Default'
