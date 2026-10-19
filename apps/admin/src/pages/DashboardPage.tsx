import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from 'react-router-dom'
import { Avatar, Button, Card, EmptyState, RoleBadge, Spinner, StatusBadge } from '../components/ui'
import { ArrowUpRightIcon, PlusIcon } from '../components/icons'
import { api } from '../lib/api'
import { formatDate, relativeTime } from '../lib/format'

function uptime(seconds: number): string {
  if (seconds < 60) return `${seconds}s`
  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) return `${minutes}m`
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return `${hours}h ${minutes % 60}m`
  return `${Math.floor(hours / 24)}d ${hours % 24}h`
}

export function DashboardPage() {
  const navigate = useNavigate()
  const overview = useQuery({ queryKey: ['overview'], queryFn: api.overview })
  const health = useQuery({ queryKey: ['health'], queryFn: api.health, refetchInterval: 30_000 })

  const data = overview.data
  const total = data?.totalUsers ?? 0

  const kpis: { label: string; value: number | undefined; tone?: string }[] = [
    { label: 'Accounts', value: data?.totalUsers },
    { label: 'Active', value: data?.activeUsers, tone: 'active' },
    { label: 'Invited', value: data?.invitedUsers, tone: 'invited' },
    { label: 'Suspended', value: data?.suspendedUsers, tone: 'suspended' },
    { label: 'New 7d', value: data?.newUsers7d },
    { label: 'Signed in 7d', value: data?.signedIn7d, tone: 'active' },
    { label: 'Never signed in', value: data?.neverSignedIn, tone: 'muted' },
    { label: 'Groups', value: data?.groupCount },
  ]

  return (
    <>
      <div className="kpi-strip">
        {kpis.map((kpi) => (
          <div className={`kpi${kpi.tone ? ` kpi-${kpi.tone}` : ''}`} key={kpi.label}>
            <span className="kpi-label">{kpi.label}</span>
            <span className="kpi-value">
              {overview.isPending ? <span className="skeleton-bar skeleton-stat" /> : (kpi.value ?? 0)}
            </span>
          </div>
        ))}
      </div>

      <Card className="panel">
        <div className="snapshot">
          <section>
            <div className="panel-header">
              <h2 className="panel-title">Role distribution</h2>
              <Link className="link-quiet" to="/roles">
                Roles <ArrowUpRightIcon size={12} />
              </Link>
            </div>

            {overview.isPending ? (
              <div className="panel-loading">
                <Spinner />
              </div>
            ) : (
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
            )}
          </section>

          <section className="snapshot-side">
            <div className="panel-header">
              <h2 className="panel-title">Runtime</h2>
              <span className={`status status-${health.isError ? 'suspended' : 'active'}`}>
                <span className="status-dot" />
                {health.isError ? 'Unreachable' : 'Healthy'}
              </span>
            </div>

            <dl className="meta-list">
              <div>
                <dt>Version</dt>
                <dd>{health.data?.version ?? '—'}</dd>
              </div>
              <div>
                <dt>Environment</dt>
                <dd>{health.data?.env ?? '—'}</dd>
              </div>
              <div>
                <dt>Uptime</dt>
                <dd>{health.data ? uptime(health.data.uptimeSeconds) : '—'}</dd>
              </div>
              <div>
                <dt>Database</dt>
                <dd>PostgreSQL</dd>
              </div>
            </dl>
          </section>
        </div>
      </Card>

      <Card className="panel panel-flush">
        <div className="panel-bar">
          <div>
            <h2 className="panel-title">Recent accounts</h2>
            <p className="panel-subtitle">Newest first, capped at ten rows.</p>
          </div>
          <div className="panel-bar-actions">
            <Link className="link-quiet" to="/users">
              All accounts <ArrowUpRightIcon size={12} />
            </Link>
            <Button
              size="sm"
              variant="secondary"
              icon={<PlusIcon size={13} />}
              onClick={() => navigate('/users?new=1')}
            >
              Add user
            </Button>
          </div>
        </div>

        {overview.isPending ? (
          <div className="panel-loading">
            <Spinner />
          </div>
        ) : data && data.recentUsers.length > 0 ? (
          <div className="table-scroll">
            <table className="table">
              <thead>
                <tr>
                  <th>User</th>
                  <th>Username</th>
                  <th>Email</th>
                  <th>Role</th>
                  <th>Status</th>
                  <th>Joined</th>
                  <th>Last sign-in</th>
                </tr>
              </thead>
              <tbody>
                {data.recentUsers.map((row) => (
                  <tr key={row.id} className="row-clickable" onClick={() => navigate(`/users/${row.id}`)}>
                    <td>
                      <span className="cell-user">
                        <Avatar name={row.name} size={22} />
                        <span className="cell-name">{row.name}</span>
                      </span>
                    </td>
                    <td className="cell-handle">@{row.username}</td>
                    <td className="cell-muted">{row.email || '—'}</td>
                    <td>
                      <RoleBadge role={row.role} />
                    </td>
                    <td>
                      <StatusBadge status={row.status} />
                    </td>
                    <td className="cell-muted">{formatDate(row.createdAt)}</td>
                    <td className="cell-muted">{relativeTime(row.lastLoginAt)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <EmptyState
            title="No accounts yet"
            description="Create the first account to start building your team."
            action={
              <Button
                size="sm"
                variant="primary"
                icon={<PlusIcon size={14} />}
                onClick={() => navigate('/users?new=1')}
              >
                Add user
              </Button>
            }
          />
        )}
      </Card>
    </>
  )
}
