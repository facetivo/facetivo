import { useQuery } from '@tanstack/react-query'
import { api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { EmptyState, Spinner } from '@console/components/ui'

/**
 * The datasets this person may ask, as a list rather than as something the model says it has.
 *
 * Two kinds sit beside each other and are not the same thing: one an engineer described and shared,
 * which may be asked by anybody it was shared with; and one built in a conversation, which is
 * nobody else's business. The chip says which, because the difference decides who can ever see it.
 *
 * Read-only on purpose: this page is the catalogue, and a dataset is described where it is made —
 * in the console by an engineer, or in a run by whoever needs one.
 */
export function DatasetsPage() {
  const { t } = useI18n()
  const listQuery = useQuery({
    queryKey: ['datasets'],
    queryFn: () => api.listDatasets({ pageSize: 100 }),
  })
  const datasets = listQuery.data?.items ?? []

  return (
    <main className="wb-main">
      <header className="wb-main-head">
        <h1 className="wb-title">{t('nav.datasets')}</h1>
      </header>

      {listQuery.isPending ? (
        <div className="wb-blank">
          <Spinner />
        </div>
      ) : datasets.length === 0 ? (
        <EmptyState
          title={t('datasets.workbenchEmptyTitle')}
          description={t('datasets.workbenchEmptyDescription')}
        />
      ) : (
        <div className="wb-dataset-list">
          {datasets.map((dataset) => (
            <article key={dataset.id} className="wb-dataset-card">
              <header className="wb-dataset-head">
                <span className="wb-dataset-name">{dataset.name}</span>
                <span className="access-chip">
                  {dataset.origin === 'workbench'
                    ? t('datasets.originWorkbench')
                    : t('datasets.originAdmin')}
                </span>
                {dataset.restricted ? (
                  <span className="access-chip">{t('datasets.tabAccess')}</span>
                ) : null}
              </header>
              <p className="wb-dataset-meta">
                {dataset.dataSourceName}
                {' · '}
                {dataset.columnCount} {t('datasets.columns')}
                {' · '}
                {dataset.measureCount} {t('datasets.measures')}
                {' · '}
                {dataset.slug}
              </p>
              {dataset.description ? (
                <p className="wb-dataset-description">{dataset.description}</p>
              ) : null}
              {dataset.origin === 'workbench' ? (
                <p className="wb-dataset-note">{t('datasets.originHint')}</p>
              ) : null}
            </article>
          ))}
        </div>
      )}
    </main>
  )
}
