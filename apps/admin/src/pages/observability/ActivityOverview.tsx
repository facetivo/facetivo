import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { ArrowUpRightIcon, RefreshIcon } from '@console/components/icons'
import { Card, IconButton, InfoTip } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { useAuth } from '@console/state/auth'
import { adminApi as api } from '@console/lib/api'
import { AdminLoadError, AdminLoading } from '../../components/AdminQueryFeedback'
import { ActivitySummary, QueryHealth, VisitTrend, type ActivityTab } from './ActivitySummary'
import { activityRange } from './insightsRange'

export function ActivityOverview() {
  const { t } = useI18n()
  const { can } = useAuth()
  const [at, setAt] = useState(() => new Date().toISOString())
  const { period, days } = activityRange(new URLSearchParams(), at)
  const report = useQuery({
    queryKey: ['overview-activity', period],
    queryFn: () => api.activityOverview(period),
  })
  function link(tab: ActivityTab, date?: string) {
    const params = new URLSearchParams({ days: String(days), at, tab })
    if (date) params.set('date', date)
    return '/insights?' + params
  }
  return <section className="activity-home">
    <div className="activity-heading">
      <div className="activity-tools">
        <h2 className="panel-title">{t('insights.workbench')}</h2>
        <span>{t('insights.lastDays', { n: days })}</span>
        <InfoTip label={t('insights.workbench')}>{t('insights.totalsHelp')}</InfoTip>
      </div>
      <div className="activity-tools">
        {can('analytics:people') && <Link className="link-quiet" to={link('tokens')}>{t('insights.tokens')} <ArrowUpRightIcon size={13} /></Link>}
        <Link className="link-quiet" to={link('path')}>{t('nav.insights')} <ArrowUpRightIcon size={13} /></Link>
        <IconButton type="button" label={t('common.refresh')} loading={report.isFetching}
          onClick={() => setAt(new Date().toISOString())}><RefreshIcon size={16} /></IconButton>
      </div>
    </div>
    {report.isError ? <AdminLoadError error={report.error} retrying={report.isFetching} retry={() => void report.refetch()} />
      : report.isPending ? <AdminLoading /> : <>
        <ActivitySummary totals={report.data.totals} link={tab => {
          if (tab === 'users' && !can('analytics:people')) return undefined
          if (tab === 'sessions' && !can('analytics:sessions')) return undefined
          return link(tab)
        }} />
        <div className="activity-home-grid">
          <Card className="panel">
            <VisitTrend period={period} days={report.data.days} link={date => link('path', date)} />
          </Card>
          <Card className="panel">
            <QueryHealth data={report.data} period={period} home />
          </Card>
        </div>
      </>}
  </section>
}
