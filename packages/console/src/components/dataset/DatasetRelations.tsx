import { Button, Combobox, Input } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { press } from '@console/lib/analytics'
import { adminApi as api } from '@console/lib/api'
import { useToast } from '@console/state/toast'
import type { Dataset, DatasetRelation } from '@console/types'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { useState } from 'react'

/**
 * Which datasets this one may be joined with, as chips: a name and a way to drop it, plus one
 * control that adds another. A join is an act between two datasets, so the decision is one chip per
 * pair, read from either side.
 */
export function DatasetRelations({ datasetID, canWrite }: { datasetID: string; canWrite: boolean }) {
  const { t, errorText } = useI18n()
  const { push } = useToast()
  const [busy, setBusy] = useState(false)

  const relations = useQuery({
    queryKey: ['dataset-relations', datasetID],
    queryFn: () => api.datasetRelations(datasetID),
  })
  // What it may be related to: the datasets this person can see, minus itself and minus the ones
  // already here.
  const [search, setSearch] = useState('')
  const choices = useInfiniteQuery({
    queryKey: ['datasets', 'for-relations', search],
    queryFn: ({ pageParam }) => api.listDatasets({ q: search, pageSize: 20, page: pageParam }),
    initialPageParam: 1,
    getNextPageParam: (last) => last.page * last.pageSize < last.total ? last.page + 1 : undefined,
    enabled: canWrite,
  })

  const run = async (work: () => Promise<unknown>) => {
    setBusy(true)
    try {
      await work()
      await relations.refetch()
    } catch (error) {
      push('error', errorText(error))
    } finally {
      setBusy(false)
    }
  }

  const rows = relations.data?.relations ?? []
  const peers = rows.map((one: DatasetRelation) => one.lowDatasetId === datasetID
    ? { id: one.highDatasetId, name: one.highName }
    : { id: one.lowDatasetId, name: one.lowName })
  const known = new Set(peers.map((one) => one.id))
  const options = (choices.data?.pages.flatMap((page) => page.items) ?? []).filter((one: Dataset) => one.id !== datasetID && !known.has(one.id))

  return (
    <div className="dataset-relations">
      <p className="dataset-relations-note">{t('datasets.relationsHint')}</p>
      {canWrite ? <Input aria-label={t('datasets.searchLabel')} placeholder={t('datasets.searchPlaceholder')} value={search} onChange={(event) => setSearch(event.target.value)} /> : null}
      <div className="dataset-relations-chips">
        {peers.map((peer) => (
          <span key={peer.id} className="dataset-relations-chip">
            {peer.name ?? peer.id}
            <button
              type="button"
              className="dataset-relations-drop"
              aria-label={t('datasets.removeRelation')}
              title={t('datasets.removeRelation')}
              disabled={!canWrite || busy}
              onClick={() => {
                press('dataset.relation.remove')
                void run(() => api.unrelateDataset(datasetID, peer.id))
              }}
            >
              ×
            </button>
          </span>
        ))}
        <Combobox
          className="dataset-relations-add"
          value=""
          placeholder={t('datasets.addRelation')}
          aria-label={t('datasets.addRelation')}
          disabled={!canWrite || busy || options.length === 0}
          options={options.map((one) => ({ value: one.id, label: one.name }))}
          onChange={(id) => {
            if (!id) return
            press('dataset.relation.add')
            void run(() => api.relateDataset(datasetID, { dataset: id }))
          }}
        />
      </div>
      {choices.hasNextPage ? <Button size="sm" disabled={choices.isFetching} onClick={() => void choices.fetchNextPage()}>{t('common.loadMore')}</Button> : null}
      {relations.isError || choices.isError ? <p role="alert">{errorText(relations.error ?? choices.error)}</p> : null}
    </div>
  )
}
