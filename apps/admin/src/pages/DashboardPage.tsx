import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { Avatar, EmptyState, StatusBadge } from '@console/components/ui'
import { AdminLoadError, AdminLoading } from '../components/AdminQueryFeedback'
import { ActivityOverview } from './observability/ActivityOverview'
import { RoleBadge } from '../components/RoleBadge'
import { useIconHint } from '@console/components/IconHints'
import { ArrowUpRightIcon, PlusIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { adminApi as api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import type { MessageKey } from '@console/i18n/locales'

export function DashboardPage() {
  const { t, locale, date, relative } = useI18n()
  const { can } = useAuth()
  const addUser = t('users.add')
  const hint = useIconHint(addUser)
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

  const accountStates: { key: MessageKey; value: number | undefined; tone: string }[] = [
    { key: 'dashboard.active', value: data?.activeUsers, tone: 'active' },
    { key: 'dashboard.invited', value: data?.invitedUsers, tone: 'invited' },
    { key: 'dashboard.suspended', value: data?.suspendedUsers, tone: 'suspended' },
  ]
  const numbers = new Intl.NumberFormat(locale)
  const percentages = new Intl.NumberFormat(locale, { style: 'percent', maximumFractionDigits: 1 })
  const value = (count?: number) => overview.isPending ? <span className="skeleton-bar skeleton-stat" /> : count === undefined ? '—' : numbers.format(count)

  return (
    <div className="admin-overview">
      {can('analytics:read') && <ActivityOverview />}
      {overview.isError ? <AdminLoadError error={overview.error} retrying={overview.isFetching} retry={() => void overview.refetch()} /> : null}
      <div className="admin-overview-grid">
        <div className="overview-accounts">
          <section aria-busy={overview.isPending || undefined}>
            <h2 className="panel-title">{t('dashboard.accountStatus')}</h2>
            <dl className="overview-totals">
              <div><dt>{t('dashboard.accounts')}</dt><dd>{value(data?.totalUsers)}</dd></div>
              <div><dt>{t('nav.groups')}</dt><dd>{value(data?.groupCount)}</dd></div>
            </dl>
            {total > 0 && <div className="overview-status-bar" aria-hidden="true">
              {accountStates.map(state => <span key={state.key} className={`kpi-${state.tone}`}
                style={{ width: `${(state.value ?? 0) / total * 100}%` }} />)}
            </div>}
            <dl className="overview-account-states">
              {accountStates.map((state) => <div key={state.key} className={`kpi-${state.tone}`}>
                <dt className="kpi-label">{t(state.key)}</dt>
                <dd>{value(state.value)}</dd>
              </div>)}
            </dl>
          </section>
          <section className="overview-roles">
            <div className="panel-header">
              <h2 className="panel-title">{t('dashboard.roleDistribution')}</h2>
              <Link className="link-quiet" to="/access">
                {t('nav.access')} <ArrowUpRightIcon size={12} />
              </Link>
            </div>

            {overview.isPending ? <AdminLoading /> : data ? (
              <div className="role-bars">
                {data.roleBreakdown.map((role) => {
                  const share = total === 0 ? 0 : role.memberCount / total
                  const label = share > 0 && share < 0.001 ? `<${percentages.format(0.001)}` : percentages.format(share)
                  return (
                    <div className="role-bar-row" key={role.key}>
                      <div className="role-bar-label">
                        <RoleBadge role={role.key} />
                        <span className="role-bar-count">{numbers.format(role.memberCount)}</span>
                      </div>
                      <div className="role-bar-track">
                        <span
                          className={`role-bar-fill role-bar-${role.key}`}
                          style={{ width: `${share * 100}%` }}
                        />
                      </div>
                      <span className="role-bar-share">{label}</span>
                    </div>
                  )
                })}
              </div>
            ) : null}
          </section>
        </div>

        <div className="overview-system">
          <section>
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
          <section className="overview-activity" aria-busy={overview.isPending || undefined}>
            <h2 className="panel-title">{t('dashboard.accountActivity')}</h2>
            <dl className="meta-list">
              <div><dt>{t('dashboard.new7d')}</dt><dd>{value(data?.newUsers7d)}</dd></div>
              <div><dt>{t('dashboard.signedIn7d')}</dt><dd>{value(data?.signedIn7d)}</dd></div>
              <div><dt>{t('dashboard.neverSignedIn')}</dt><dd>{value(data?.neverSignedIn)}</dd></div>
            </dl>
          </section>
        </div>
      </div>

      <section className="overview-recent">
        <div className="panel-bar">
          <div>
            <h2 id="overview-recent" className="panel-title">{t('dashboard.recentAccounts')}</h2>
            <p className="panel-subtitle">{t('dashboard.recentAccountsHint')}</p>
          </div>
          <div className="panel-bar-actions">
            <Link className="link-quiet" to="/users">
              {t('dashboard.allAccounts')} <ArrowUpRightIcon size={12} />
            </Link>
            {can('platform:users:create') ? <Link className="icon-btn resource-create" to="/users?new=1" aria-label={addUser} {...hint}>
              <PlusIcon size={18} />
            </Link> : null}
          </div>
        </div>

        {overview.isPending ? <AdminLoading /> : data && data.recentUsers.length > 0 ? (
          <div className="table-scroll" tabIndex={0} role="region" aria-labelledby="overview-recent">
            <table className="table">
              <thead>
                <tr>
                  <th>{t('users.colUser')}</th>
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
                        <Avatar name={row.name} size={30} />
                        <span className="overview-account-identity">
                          <span className="cell-name">{row.name}</span>
                          <span className="cell-handle">@{row.username}</span>
                        </span>
                      </Link>
                    </td>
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
      </section>
    </div>
  )
}
