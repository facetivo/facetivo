import { Navigate, Route, Routes, useLocation } from 'react-router-dom'
import { AppLayout } from './layouts/AppLayout'
import { AccessPage } from './pages/AccessPage'
import { ChangePasswordPage } from './pages/ChangePasswordPage'
import { DashboardPage } from './pages/DashboardPage'
import { DataSourcesPage } from './pages/DataSourcesPage'
import { LoginPage } from './pages/LoginPage'
import { ProvidersPage } from './pages/ProvidersPage'
import { UsersPage } from './pages/UsersPage'
import { useAuth } from '@console/state/auth'
import { Spinner } from '@console/components/ui'

function RequireAuth() {
  const { user, ready } = useAuth()
  const location = useLocation()

  if (!ready) {
    return (
      <div className="boot-screen">
        <Spinner size={20} />
      </div>
    )
  }
  if (!user) {
    return <Navigate to="/login" replace state={{ from: location.pathname }} />
  }
  if (user.mustChangePassword) {
    return <Navigate to="/change-password" replace />
  }
  return <AppLayout />
}

export function App() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route path="/change-password" element={<ChangePasswordPage />} />
      <Route element={<RequireAuth />}>
        <Route index element={<Navigate to="/overview" replace />} />
        <Route path="/overview" element={<DashboardPage />} />
        <Route path="/users" element={<UsersPage />} />
        <Route path="/users/:userId" element={<UsersPage />} />
        <Route path="/access" element={<AccessPage />} />
        <Route path="/providers" element={<ProvidersPage />} />
        <Route path="/datasources" element={<DataSourcesPage />} />
        <Route path="/groups" element={<Navigate to="/access" replace />} />
        <Route path="/roles" element={<Navigate to="/access" replace />} />
      </Route>
      <Route path="*" element={<Navigate to="/overview" replace />} />
    </Routes>
  )
}
