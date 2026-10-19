import { useQuery } from '@tanstack/react-query'
import { Card, EmptyState, RoleBadge, Spinner } from '../components/ui'
import { api } from '../lib/api'

export function RolesPage() {
  const rolesQuery = useQuery({ queryKey: ['roles'], queryFn: api.roles })

  return (
    <>
      <div className="table-card">
        <div className="panel-bar">
          <div>
            <h2 className="panel-title">Built-in roles</h2>
            <p className="panel-subtitle">Seeded on first migration; read-only for now.</p>
          </div>
        </div>

        {rolesQuery.isPending ? (
          <div className="panel-loading">
            <Spinner />
          </div>
        ) : rolesQuery.isError ? (
          <EmptyState title="Roles unavailable" description="The API did not return the role list." />
        ) : (
          <div className="table-scroll">
            <table className="table table-roles">
              <thead>
                <tr>
                  <th>Role</th>
                  <th>Description</th>
                  <th className="cell-number">Rank</th>
                  <th className="cell-number">Members</th>
                  <th>Type</th>
                </tr>
              </thead>
              <tbody>
                {(rolesQuery.data?.items ?? []).map((role) => (
                  <tr key={role.key}>
                    <td>
                      <RoleBadge role={role.key} />
                    </td>
                    <td className="cell-muted">{role.description}</td>
                    <td className="cell-number">{role.rank}</td>
                    <td className="cell-number">{role.memberCount}</td>
                    <td className="cell-muted">{role.builtin ? 'Built-in' : 'Custom'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      <Card className="panel panel-note">
        <h2 className="panel-title">How access resolves</h2>
        <ol className="note-list">
          <li>
            <span className="note-index">1</span>
            <div>
              <p className="note-heading">Authenticate</p>
              <p className="note-copy">A signed session cookie identifies the caller on every request.</p>
            </div>
          </li>
          <li>
            <span className="note-index">2</span>
            <div>
              <p className="note-heading">Compare rank</p>
              <p className="note-copy">
                Account changes require a strictly higher role rank. Owners sit above admins, admins above
                members.
              </p>
            </div>
          </li>
          <li>
            <span className="note-index">3</span>
            <div>
              <p className="note-heading">Protect invariants</p>
              <p className="note-copy">
                The last owner cannot be demoted, suspended, or deleted — and nobody can delete themselves.
              </p>
            </div>
          </li>
        </ol>
        <p className="note-footnote">
          Extension point: add a <code>permissions</code> table and replace rank checks with capability
          grants.
        </p>
      </Card>
    </>
  )
}
