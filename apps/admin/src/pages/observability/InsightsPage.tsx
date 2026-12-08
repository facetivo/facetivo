import { useQuery } from '@tanstack/react-query'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { Combobox, EmptyState } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { useAuth } from '@console/state/auth'
import { adminApi as api, ApiError } from '@console/lib/api'
import { AdminLoadError, AdminLoading } from '../../components/AdminQueryFeedback'
import { INSIGHTS_RANGES, insightsRange } from './insightsRange'

/** Seconds, because a page is read for seconds and "12345ms" is not a duration anybody reads. */
function seconds(milliseconds: number | null | undefined): string {
  if (milliseconds === null || milliseconds === undefined) return '—'
  if (milliseconds < 1000) return `${milliseconds}ms`
  return `${(milliseconds / 1000).toFixed(1)}s`
}

/**
 * How the product is used, in aggregate. The page counts people; the filter is the way into one.
 */
export function InsightsPage() {
  const { t, locale } = useI18n()
  const { can } = useAuth()
  const navigate = useNavigate()
  // A heavier grant than the aggregate: without it the picker is not drawn.
  const maySeePeople = can('analytics:people')
  const [params, setParams] = useSearchParams()
  const range = insightsRange(params)
  const labelDays = new Intl.NumberFormat(locale, { style: 'unit', unit: 'day', unitDisplay: 'long' })

  const from = new Date(Date.now() - range * 24 * 3600_000).toISOString()
  const insights = useQuery({
    queryKey: ['insights', range],
    queryFn: () => api.insights({ from }),
  })
  const people = useQuery({
    queryKey: ['insightPeople', range],
    queryFn: () => api.people({ from }),
    enabled: maySeePeople,
  })

  // A 403 is an answer; a strip of zeroes would be a lie about the product having no users.
  if (insights.error instanceof ApiError && insights.error.status === 403) {
    return (
      <EmptyState title={t('insights.denied')} description={t('insights.deniedHint')} />
    )
  }
  const entities = insights.data?.entities ?? []
  const facts = insights.data?.conversations
  const actions = insights.data?.actions ?? []
  const failures = insights.data?.failures ?? []
  const failedRate = facts && facts.queries > 0 ? (facts.failed / facts.queries) * 100 : 0

  return (
    <div className="section">
      <div className="insight-bar" aria-busy={insights.isPending || undefined}>
        <div className="insight-stat">
          <span className="insight-stat-label">{t('insights.conversations')}</span>
          <span className="insight-stat-value">{facts?.conversations ?? '—'}</span>
          {facts ? <span className="insight-stat-note">{facts.withQueries} {t('insights.withQueries')}</span> : null}
        </div>
        <div className="insight-stat">
          <span className="insight-stat-label">{t('insights.sqlPerConversation')}</span>
          <span className="insight-stat-value">{facts?.sqlPerConversation.toFixed(1) ?? '—'}</span>
          {facts ? <span className="insight-stat-note">p90 {facts.p90SqlPerConversation}</span> : null}
        </div>
        <div className="insight-stat">
          <span className="insight-stat-label">{t('insights.failed')}</span>
          <span className="insight-stat-value">{facts?.failed ?? '—'}</span>
          {facts ? <span className="insight-stat-note">{failedRate.toFixed(1)}%</span> : null}
        </div>
        <div className="insight-controls">
          {maySeePeople ? (
            <Combobox
              editable
              className="insight-filter"
              aria-label={t('insights.filterPerson')}
              placeholder={t('insights.filterPerson')}
              value=""
              disabled={people.isPending || people.isError}
              onChange={(actorId) => {
                const picked = (people.data?.items ?? []).find((one) => one.actorId === actorId)
                if (picked) navigate(`/insights/person/${encodeURIComponent(picked.actorId)}?${new URLSearchParams({ name: picked.name, days: String(range) })}`)
              }}
              options={(people.data?.items ?? []).map((one) => ({
                value: one.actorId,
                label: one.name || one.actorId.slice(0, 8),
                keywords: `${one.views}`,
              }))}
            />
          ) : null}
          <div className="insight-range">
            {INSIGHTS_RANGES.map((days) => (
              <button
                key={days}
                type="button"
                aria-label={labelDays.format(days)}
                aria-pressed={days === range}
                onClick={() => setParams(days === 30 ? {} : { days: String(days) })}
              >
                {days}d
              </button>
            ))}
          </div>
        </div>
      </div>

      {maySeePeople && people.isError ? <AdminLoadError error={people.error} retrying={people.isFetching} retry={() => void people.refetch()} /> : null}
      {insights.isPending ? <AdminLoading /> : insights.isError ? (
        <AdminLoadError error={insights.error} retrying={insights.isFetching} retry={() => void insights.refetch()} />
      ) : (
        <>
          {entities.length === 0 ? (
            <EmptyState title={t('insights.noEntities')} description={t('insights.noEntitiesHint')} />
          ) : (
            <div className="table-scroll insight-table-scroll" role="region" aria-label={t('insights.entity')} tabIndex={0}>
              <table className="data-table" style={{ minWidth: '43rem' }}>
                <colgroup>
                  <col />
                  <col style={{ width: '7rem' }} />
                  <col style={{ width: '7rem' }} />
                  <col style={{ width: '7rem' }} />
                  <col style={{ width: '7rem' }} />
                  <col style={{ width: '7rem' }} />
                </colgroup>
                <thead>
                  <tr>
                    <th scope="col">{t('insights.entity')}</th>
                    <th scope="col" className="num">{t('insights.views')}</th>
                    <th scope="col" className="num">{t('insights.visitsCount')}</th>
                    <th scope="col" className="num">{t('insights.peopleCount')}</th>
                    <th scope="col" className="num">{t('insights.median')}</th>
                    <th scope="col" className="num">{t('insights.p90')}</th>
                  </tr>
                </thead>
                <tbody>
                  {entities.map((one) => (
                    <tr key={one.entity}>
                      <td>{one.entity}</td>
                      <td className="num">{one.views}</td>
                      <td className="num">{one.visits}</td>
                      <td className="num">{one.people}</td>
                      <td className="num">{seconds(one.dwellP50Ms)}</td>
                      <td className="num">{seconds(one.dwellP90Ms)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}

          <h2 className="insight-heading">{t('insights.actions')}</h2>
          {actions.length === 0 ? (
            <p className="insight-empty">{t('insights.noActions')}</p>
          ) : (
            <div className="table-scroll insight-table-scroll" role="region" aria-label={t('insights.actions')} tabIndex={0}>
              <table className="data-table" style={{ minWidth: '26rem' }}>
                <colgroup>
                  <col />
                  <col style={{ width: '7rem' }} />
                  <col style={{ width: '7rem' }} />
                </colgroup>
                <thead>
                  <tr>
                    <th scope="col">{t('insights.action')}</th>
                    <th scope="col" className="num">{t('insights.count')}</th>
                    <th scope="col" className="num">{t('insights.peopleCount')}</th>
                  </tr>
                </thead>
                <tbody>
                  {actions.map((one) => (
                    <tr key={one.target}>
                      <td className="mono">{one.target}</td>
                      <td className="num">{one.count}</td>
                      <td className="num">{one.people}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}

          <h2 className="insight-heading">{t('insights.failures')}</h2>
          {failures.length === 0 ? (
            <p className="insight-empty">{t('insights.noFailures')}</p>
          ) : (
            <div className="table-scroll insight-table-scroll" role="region" aria-label={t('insights.failures')} tabIndex={0}>
              <table className="data-table" style={{ minWidth: '29rem' }}>
                <colgroup>
                  <col />
                  <col style={{ width: '7rem' }} />
                  <col style={{ width: '7rem' }} />
                  <col style={{ width: '7rem' }} />
                </colgroup>
                <thead>
                  <tr>
                    <th scope="col">{t('insights.dataset')}</th>
                    <th scope="col" className="num">{t('insights.failedCount')}</th>
                    <th scope="col" className="num">{t('insights.total')}</th>
                    <th scope="col" className="num">{t('insights.rate')}</th>
                  </tr>
                </thead>
                <tbody>
                  {failures.map((one) => (
                    <tr key={one.dataset}>
                      <td>{one.dataset}</td>
                      <td className="num">{one.failed}</td>
                      <td className="num">{one.total}</td>
                      <td className="num">{one.total ? Math.round((one.failed / one.total) * 100) : 0}%</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </>
      )}
    </div>
  )
}
