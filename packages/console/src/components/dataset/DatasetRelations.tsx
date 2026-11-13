import { useI18n } from '@console/i18n'
import { press } from '@console/lib/analytics'
import { api } from '@console/lib/api'
import { useToast } from '@console/state/toast'
import type { Dataset, DatasetRelation } from '@console/types'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'

/**
 * Which datasets this one may be joined with, as chips: a name and a way to drop it, plus one
 * control that adds another. A join is an act between two datasets, so the decision is one chip per
 * pair, read from either side.
 */
export function DatasetRelations({ datasetID, canWrite }: { datasetID: string; canWrite: boolean }) {
  const { t } = useI18n()
  const { push } = useToast()
  const [busy, setBusy] = useState(false)

  const relations = useQuery({
    queryKey: ['dataset-relations', datasetID],
    queryFn: () => api.datasetRelations(datasetID),
  })
  // What it may be related to: the datasets this person can see, minus itself and minus the ones
  // already here.
  const choices = useQuery({
    queryKey: ['datasets', 'for-relations'],
    queryFn: () => api.listDatasets({ pageSize: 200 }),
  })

  const run = async (work: () => Promise<unknown>) => {
    setBusy(true)
    try {
      await work()
      await relations.refetch()
    } catch (error) {
      push('error', error instanceof Error ? error.message : String(error))
    } finally {
      setBusy(false)
    }
  }

  const rows = relations.data?.relations ?? []
  const peers = rows.map((one: DatasetRelation) => one.lowDatasetId === datasetID
    ? { id: one.highDatasetId, name: one.highName }
    : { id: one.lowDatasetId, name: one.lowName })
  const known = new Set(peers.map((one) => one.id))
  const options = (choices.data?.items ?? []).filter((one: Dataset) => one.id !== datasetID && !known.has(one.id))

  return (
    <div className="dataset-relations">
      <p className="dataset-relations-note">{t('datasets.relationsHint')}</p>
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
        <select
          className="dataset-relations-add"
          value=""
          aria-label={t('datasets.addRelation')}
          disabled={!canWrite || busy || options.length === 0}
          onChange={(event) => {
            const id = event.target.value
            if (id) {
              press('dataset.relation.add')
              void run(() => api.relateDataset(datasetID, { dataset: id }))
            }
          }}
        >
          <option value="">{t('datasets.addRelation')}</option>
          {options.map((one) => <option key={one.id} value={one.id}>{one.name}</option>)}
        </select>
      </div>
    </div>
  )
}
