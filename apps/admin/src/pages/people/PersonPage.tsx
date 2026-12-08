import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { EmptyState, Modal } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { useAuth } from '@console/state/auth'
import { Link, useSearchParams } from 'react-router-dom'
import { adminApi as api } from '@console/lib/api'
import { SessionTrail } from '../../components/SessionTrail'
import { AdminLoadError, AdminLoading } from '../../components/AdminQueryFeedback'
import { insightsRange } from '../observability/insightsRange'

/** Seconds, because a page is read for seconds. */
function seconds(milliseconds: number | null | undefined): string {
  if (milliseconds === null || milliseconds === undefined) return '—'
  if (milliseconds < 1000) return `${milliseconds}ms`
  return `${(milliseconds / 1000).toFixed(1)}s`
}

/**
 * One person: their numbers first, their visits second. Two readings of the same events, granted
 * separately — without the heavier one the page still says how much, and why it stops there.
 */
export function PersonPage({ actorId, name }: { actorId: string; name: string }) {
  const { t, dateTime, locale } = useI18n()
  const { can } = useAuth()
  const [params] = useSearchParams()
  const [session, setSession] = useState('')
  const range = insightsRange(params)
  const from = new Date(Date.now() - range * 24 * 3600_000).toISOString()
  const windowLabel = new Intl.NumberFormat(locale, { style: 'unit', unit: 'day', unitDisplay: 'long' }).format(range)

  const maySeePeople = can('analytics:people')
  const maySeeSessions = can('analytics:sessions')
  const detail = useQuery({
    queryKey: ['personDetail', actorId, range],
    queryFn: () => api.personDetail(actorId, { from }),
    enabled: Boolean(actorId) && maySeePeople,
  })
  const visits = useQuery({
    queryKey: ['personSessions', actorId, range],
    queryFn: () => api.sessions({ actor: actorId, from }),
    enabled: Boolean(actorId) && maySeePeople && maySeeSessions,
  })

  if (!maySeePeople) {
    return <EmptyState title={t('insights.peopleDenied')} description={t('insights.peopleDeniedHint')} />
  }

  const facts = detail.data
  const personName = facts?.name || name || actorId.slice(0, 8)
  const entities = facts?.entities ?? []
  const rows = visits.data?.items ?? []

  return (
    <div className="section">
      <Link className="insight-back" to={range === 30 ? '/insights' : `/insights?days=${range}`}>
        ← {t('insights.backToOverview')}
      </Link>
      <div className="insight-bar">
        <div className="insight-stat">
          <span className="insight-stat-label">{t('insights.who')}</span>
          <span className="insight-stat-value" title={personName}>{personName}</span>
        </div>
        <div className="insight-stat">
          <span className="insight-stat-label">{t('insights.visitsCount')}</span>
          <span className="insight-stat-value">{facts?.sessions ?? '—'}</span>
          <span className="insight-stat-note">{windowLabel}</span>
        </div>
        <div className="insight-stat">
          <span className="insight-stat-label">{t('insights.read')}</span>
          <span className="insight-stat-value">{seconds(facts?.readMs)}</span>
        </div>
        <div className="insight-stat">
          <span className="insight-stat-label">{t('insights.views')}</span>
          <span className="insight-stat-value">{facts?.views ?? '—'}</span>
        </div>
      </div>

      {detail.isPending ? <AdminLoading /> : detail.isError ? (
        <AdminLoadError error={detail.error} retrying={detail.isFetching} retry={() => void detail.refetch()} />
      ) : entities.length === 0 ? (
        <EmptyState title={t('insights.noEntities')} description={t('insights.noEntitiesHint')} />
      ) : (
        <>
          <div className="table-scroll insight-table-scroll" role="region" aria-label={t('insights.entity')} tabIndex={0}>
            <table className="data-table" style={{ minWidth: '36rem' }}>
              <colgroup>
                <col />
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
                    <td className="num">{seconds(one.dwellP50Ms)}</td>
                    <td className="num">{seconds(one.dwellP90Ms)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}

      {!maySeeSessions ? (
        <p className="insight-empty">{t('insights.sessionsDenied')}</p>
      ) : visits.isPending ? <AdminLoading /> : visits.isError ? (
        <AdminLoadError error={visits.error} retrying={visits.isFetching} retry={() => void visits.refetch()} />
      ) : rows.length === 0 ? (
        <EmptyState title={t('insights.noVisits')} description={t('insights.noVisitsHint')} />
      ) : (
        <div className="table-scroll insight-table-scroll" role="region" aria-label={t('insights.visitsCount')} tabIndex={0}>
          <table className="data-table" style={{ minWidth: '38rem' }}>
            <colgroup>
              <col style={{ width: '7rem' }} />
              <col style={{ width: '6rem' }} />
              <col style={{ width: '6rem' }} />
              <col style={{ width: '7rem' }} />
              <col />
            </colgroup>
            <thead>
              <tr>
                <th scope="col">{t('insights.session')}</th>
                <th scope="col" className="num">{t('insights.events')}</th>
                <th scope="col" className="num">{t('insights.views')}</th>
                <th scope="col" className="num">{t('insights.read')}</th>
                <th scope="col" className="num">{t('insights.started')}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((one) => (
                <tr
                  key={one.sessionId}
                  className="row-link"
                  onClick={() => setSession(one.sessionId)}
                >
                  <td className="mono">
                    <button type="button" className="link-quiet" title={one.sessionId}>{one.sessionId.slice(0, 8)}</button>
                  </td>
                  <td className="num">{one.events}</td>
                  <td className="num">{one.views}</td>
                  <td className="num">{seconds(one.visibleMs)}</td>
                  <td className="num">{dateTime(one.startedAt)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <Modal
        open={Boolean(session)}
        onClose={() => setSession('')}
        title={`${t('insights.sequence')} · ${session.slice(0, 8)}`}
        size="xl"
      >
        {session ? <SessionTrail sessionId={session} /> : null}
      </Modal>
    </div>
  )
}
