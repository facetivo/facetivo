import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { Avatar, Card, EmptyState, StatusBadge } from '@console/components/ui'
import { AdminLoadError, AdminLoading } from '../components/AdminQueryFeedback'
import { RoleBadge } from '../components/RoleBadge'
import { ArrowUpRightIcon, PlusIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { adminApi as api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import type { MessageKey } from '@console/i18n/locales'

export function DashboardPage() {
  const { t, date, relative } = useI18n()
  const { can } = useAuth()
  const overview = useQuery({ queryKey: ['overview'], queryFn: api.overview })
  const health = useQuery({ queryKey: ['health'], queryFn: api.health, refetchInterval: 30_000 })

  const data = overview.data
  const total = data?.totalUsers ?? 0
  const status = health.isError ? 'dashboard.unreachable' : health.isPending ? 'app.connecting' : 'dashboard.healthy'

  const uptime = (seconds: number) => {
    if (seconds < 60) return t('time.seconds', { n: seconds })
    const minutes = Math.floor(seconds / 60)
    if (minutes < 60) return t('time.minutes', { n: minutes })
    const hours = Math.floor(minutes / 60)
    if (hours < 24) return t('time.hours', { h: hours, m: minutes % 60 })
    return t('time.days', { d: Math.floor(hours / 24), h: hours % 24 })
  }

  const kpis: { key: MessageKey; value: number | undefined; tone?: string }[] = [
    { key: 'dashboard.accounts', value: data?.totalUsers },
    { key: 'dashboard.active', value: data?.activeUsers, tone: 'active' },
    { key: 'dashboard.invited', value: data?.invitedUsers, tone: 'invited' },
    { key: 'dashboard.suspended', value: data?.suspendedUsers, tone: 'suspended' },
    { key: 'dashboard.new7d', value: data?.newUsers7d },
    { key: 'dashboard.signedIn7d', value: data?.signedIn7d, tone: 'active' },
    { key: 'dashboard.neverSignedIn', value: data?.neverSignedIn, tone: 'muted' },
    { key: 'nav.groups', value: data?.groupCount },
  ]

  return (
    <div className="admin-overview">
      {overview.isError ? <AdminLoadError error={overview.error} retrying={overview.isFetching} retry={() => void overview.refetch()} /> : null}
      <div className="kpi-strip" aria-busy={overview.isPending || undefined}>
        {kpis.map((kpi) => (
          <div className={`kpi${kpi.tone ? ` kpi-${kpi.tone}` : ''}`} key={kpi.key}>
            <span className="kpi-label">{t(kpi.key)}</span>
            <span className="kpi-value">
              {overview.isPending ? <span className="skeleton-bar skeleton-stat" /> : kpi.value === undefined ? '—' : kpi.value}
            </span>
          </div>
        ))}
      </div>

      <Card className="panel">
        <div className="snapshot">
          <section>
            <div className="panel-header">
              <h2 className="panel-title">{t('dashboard.roleDistribution')}</h2>
              <Link className="link-quiet" to="/access">
                {t('nav.access')} <ArrowUpRightIcon size={12} />
              </Link>
            </div>

            {overview.isPending ? <AdminLoading /> : data ? (
              <div className="role-bars">
                {(data?.roleBreakdown ?? []).map((role) => {
                  const share = total === 0 ? 0 : Math.round((role.memberCount / total) * 100)
                  return (
                    <div className="role-bar-row" key={role.key}>
                      <div className="role-bar-label">
                        <RoleBadge role={role.key} />
                        <span className="role-bar-count">{role.memberCount}</span>
                      </div>
                      <div className="role-bar-track">
                        <span
                          className={`role-bar-fill role-bar-${role.key}`}
                          style={{ width: `${Math.max(share, role.memberCount > 0 ? 3 : 0)}%` }}
                        />
                      </div>
                      <span className="role-bar-share">{share}%</span>
                    </div>
                  )
                })}
              </div>
            ) : null}
          </section>

          <section className="snapshot-side">
            <div className="panel-header">
              <h2 className="panel-title">{t('dashboard.runtime')}</h2>
              <span className={`status${health.isError ? ' status-suspended' : health.isPending ? '' : ' status-active'}`} role="status">
                <span className="status-dot" />
                {t(status)}
              </span>
            </div>

            <dl className="meta-list">
              <div>
                <dt>{t('dashboard.version')}</dt>
                <dd>{health.data?.version ?? '—'}</dd>
              </div>
              <div>
                <dt>{t('dashboard.environment')}</dt>
                <dd>{health.data?.env ?? '—'}</dd>
              </div>
              <div>
                <dt>{t('dashboard.uptime')}</dt>
                <dd>{health.data ? uptime(health.data.uptimeSeconds) : '—'}</dd>
              </div>
              <div>
                <dt>{t('dashboard.database')}</dt>
                <dd>PostgreSQL</dd>
              </div>
            </dl>
          </section>
        </div>
      </Card>

      <Card className="panel panel-flush">
        <div className="panel-bar">
          <div>
            <h2 className="panel-title">{t('dashboard.recentAccounts')}</h2>
            <p className="panel-subtitle">{t('dashboard.recentAccountsHint')}</p>
          </div>
          <div className="panel-bar-actions">
            <Link className="link-quiet" to="/users">
              {t('dashboard.allAccounts')} <ArrowUpRightIcon size={12} />
            </Link>
            {can('platform:users:create') ? <Link className="btn btn-secondary btn-sm" to="/users?new=1">
              <PlusIcon size={13} aria-hidden="true" />
              {t('users.add')}
            </Link> : null}
          </div>
        </div>

        {overview.isPending ? <AdminLoading /> : data && data.recentUsers.length > 0 ? (
          <div className="table-scroll">
            <table className="table">
              <thead>
                <tr>
                  <th>{t('users.colUser')}</th>
                  <th>{t('users.colUsername')}</th>
                  <th>{t('users.colEmail')}</th>
                  <th>{t('users.colRole')}</th>
                  <th>{t('users.colStatus')}</th>
                  <th>{t('users.colJoined')}</th>
                  <th>{t('users.colLastSignIn')}</th>
                </tr>
              </thead>
              <tbody>
                {data.recentUsers.map((row) => (
                  <tr key={row.id}>
                    <td>
                      <Link className="cell-user" to={`/users/${row.id}`}>
                        <Avatar name={row.name} size={22} />
                        <span className="cell-name">{row.name}</span>
                      </Link>
                    </td>
                    <td className="cell-handle">@{row.username}</td>
                    <td className="cell-muted">{row.email || '—'}</td>
                    <td>
                      <RoleBadge role={row.role} />
                    </td>
                    <td>
                      <StatusBadge status={row.status} />
                    </td>
                    <td className="cell-muted">{date(row.createdAt)}</td>
                    <td className="cell-muted">{relative(row.lastLoginAt)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : data ? (
          <EmptyState
            title={t('users.emptyTitle')}
            description={t('users.emptyDescription')}
          />
        ) : null}
      </Card>
    </div>
  )
}
