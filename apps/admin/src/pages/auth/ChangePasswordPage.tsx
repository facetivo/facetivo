import { Link, Navigate, useLocation, useNavigate } from 'react-router-dom'
import { PasswordScreen } from '@console/components/AccountScreen'
import { Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { adminApi as api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { adminReturnTo } from '../../lib/auth-navigation'
import { useTheme } from '../../lib/theme'

export function ChangePasswordPage() {
  const { user, ready, refresh, config } = useAuth()
  const { theme, toggle } = useTheme()
  const { t } = useI18n()
  const navigate = useNavigate()
  const location = useLocation()
  const destination = adminReturnTo(location.search)

  if (!ready) return <div className="boot-screen"><Spinner size={20} /></div>
  if (!user) return <Navigate to={`/login${location.search}`} replace />
  if (config?.mode === 'external') return <Navigate to={destination} replace />

  const forced = user.mustChangePassword && config?.mode === 'standalone'
  return <PasswordScreen app="admin" theme={theme} toggleTheme={toggle}
    cancel={forced ? null : <Link className="link-quiet" to={destination} replace>{t('common.cancel')}</Link>}
    changePassword={async (current, next) => {
      await api.changePassword(current, next)
      await refresh()
      navigate(destination, { replace: true })
    }} />
}
