import { useEffect } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { SignInScreen } from '@console/components/AccountScreen'
import { useAuth } from '@console/state/auth'
import { useTheme } from '../../lib/theme'
import { adminReturnTo } from '../../lib/auth-navigation'

export function LoginPage() {
  const { user, ready } = useAuth()
  const { theme, toggle } = useTheme()
  const navigate = useNavigate()
  const location = useLocation()
  const from = adminReturnTo(location.search)

  useEffect(() => {
    if (ready && user) navigate(from, { replace: true })
  }, [ready, user, from, navigate])

  return <SignInScreen app="admin" theme={theme} toggleTheme={toggle} />
}
