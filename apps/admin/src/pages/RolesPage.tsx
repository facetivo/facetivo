import { useQuery } from '@tanstack/react-query'
import { Card, EmptyState, RoleBadge, Spinner } from '../components/ui'
import { useI18n } from '../i18n'
import { api } from '../lib/api'

export function RolesPage() {
  const { t, roleDescription } = useI18n()
  const rolesQuery = useQuery({ queryKey: ['roles'], queryFn: api.roles })

  return (
    <>
      <div className="table-card">
        <div className="panel-bar">
          <div>
            <h2 className="panel-title">{t('roles.builtinTitle')}</h2>
            <p className="panel-subtitle">{t('roles.builtinSubtitle')}</p>
          </div>
        </div>

        {rolesQuery.isPending ? (
          <div className="panel-loading">
            <Spinner />
          </div>
        ) : rolesQuery.isError ? (
          <EmptyState
            title={t('roles.unavailable')}
            description={t('roles.unavailableDescription')}
          />
        ) : (
          <div className="table-scroll">
            <table className="table table-roles">
              <thead>
                <tr>
                  <th>{t('roles.colRole')}</th>
                  <th>{t('roles.colDescription')}</th>
                  <th className="cell-number">{t('roles.colRank')}</th>
                  <th className="cell-number">{t('roles.colMembers')}</th>
                  <th>{t('roles.colType')}</th>
                </tr>
              </thead>
              <tbody>
                {(rolesQuery.data?.items ?? []).map((role) => (
                  <tr key={role.key}>
                    <td>
                      <RoleBadge role={role.key} />
                    </td>
                    <td className="cell-muted">{roleDescription(role.key, role.description)}</td>
                    <td className="cell-number">{role.rank}</td>
                    <td className="cell-number">{role.memberCount}</td>
                    <td className="cell-muted">
                      {role.builtin ? t('common.builtin') : t('common.custom')}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      <Card className="panel panel-note">
        <h2 className="panel-title">{t('roles.howAccessResolves')}</h2>
        <ol className="note-list">
          <li>
            <span className="note-index">1</span>
            <div>
              <p className="note-heading">{t('roles.step1Title')}</p>
              <p className="note-copy">{t('roles.step1Copy')}</p>
            </div>
          </li>
          <li>
            <span className="note-index">2</span>
            <div>
              <p className="note-heading">{t('roles.step2Title')}</p>
              <p className="note-copy">{t('roles.step2Copy')}</p>
            </div>
          </li>
          <li>
            <span className="note-index">3</span>
            <div>
              <p className="note-heading">{t('roles.step3Title')}</p>
              <p className="note-copy">{t('roles.step3Copy')}</p>
            </div>
          </li>
        </ol>
        <p className="note-footnote">
          {t('roles.footnotePrefix')} <code>{t('roles.footnoteCode')}</code>{' '}
          {t('roles.footnoteSuffix')}
        </p>
      </Card>
    </>
  )
}
