import { lazy, Suspense } from 'react'
import { Navigate, Route, Routes, useLocation, useParams, useSearchParams } from 'react-router-dom'
import { AppLayout } from './layouts/AppLayout'
import { AccessPage } from './pages/access/AccessPage'
import { ChangePasswordPage } from './pages/auth/ChangePasswordPage'
import { DashboardPage } from './pages/DashboardPage'
import { DataSourcesPage } from './pages/datasources/DataSourcesPage'
import { AuditPage } from './pages/observability/AuditPage'
import { InsightsPage } from './pages/observability/InsightsPage'
import { PersonPage } from './pages/people/PersonPage'
import { QueryLogPage } from './pages/observability/QueryLogPage'
import { DatasetsPage } from './pages/datasets/DatasetsPage'
import { LoginPage } from './pages/auth/LoginPage'
import { ProvidersPage } from './pages/ProvidersPage'
import { SettingsPage } from './pages/SettingsPage'
import { UsersPage } from './pages/people/UsersPage'
import { useAuth } from '@console/state/auth'
import { Spinner } from '@console/components/ui'
import { authDestination } from './lib/auth-navigation'

const DataSourceSQLPage = lazy(() => import('./pages/datasources/DataSourceSQLPage').then((module) => ({ default: module.DataSourceSQLPage })))
const PrometheusPage = lazy(() => import('./pages/prometheus/PrometheusPage').then((module) => ({ default: module.PrometheusPage })))
const GuidePage = lazy(() => import('./help/GuidePage'))


function RequireAuth() {
  const { user, ready, config } = useAuth()
  const location = useLocation()

  if (!ready) {
    return (
      <div className="boot-screen">
        <Spinner size={20} />
      </div>
    )
  }
  if (!user) {
    return <Navigate to={authDestination('/login', location)} replace />
  }
  // A password somebody else typed has to be replaced before anything else, which
  // is also what the API insists on. Where there is no form to replace it on,
  // there is nowhere to send anybody, so the mark is ignored rather than turned
  // into a dead end.
  if (user.mustChangePassword && config?.mode === 'standalone') {
    return <Navigate to={authDestination('/password', location)} replace />
  }
  return <AppLayout />
}

// The person's name travels in the query string so the page can print it without a second read;
// the id is the part that decides whose page it is.
function PersonRoute() {
  const { actorId = '' } = useParams()
  const [params] = useSearchParams()
  return <PersonPage actorId={actorId} name={params.get('name') ?? ''} />
}

export function App() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route path="/password" element={<ChangePasswordPage />} />
      <Route element={<RequireAuth />}>
        <Route index element={<Navigate to="/overview" replace />} />
        <Route path="/overview" element={<DashboardPage />} />
        <Route path="/help/:topic?" element={<Suspense fallback={<Spinner />}><GuidePage /></Suspense>} />
        <Route path="/users" element={<UsersPage />} />
        <Route path="/users/:userId" element={<UsersPage />} />
        <Route path="/access" element={<AccessPage />} />
        <Route path="/settings" element={<SettingsPage />} />
        <Route path="/providers" element={<ProvidersPage />} />
        <Route path="/datasources" element={<DataSourcesPage />} />
        <Route path="/datasources/:dataSourceId/sql" element={<Suspense fallback={<Spinner />}><DataSourceSQLPage /></Suspense>} />
        <Route path="/prometheus" element={<Suspense fallback={<Spinner />}><PrometheusPage /></Suspense>} />
        <Route path="/datasets" element={<DatasetsPage />} />
        <Route path="/audit" element={<AuditPage />} />
        <Route path="/query-log" element={<QueryLogPage />} />
        <Route path="/insights" element={<InsightsPage />} />
        <Route path="/insights/person/:actorId" element={<PersonRoute />} />
        <Route path="/groups" element={<Navigate to="/access" replace />} />
        <Route path="/roles" element={<Navigate to="/access" replace />} />
      </Route>
      <Route path="*" element={<Navigate to="/overview" replace />} />
    </Routes>
  )
}
