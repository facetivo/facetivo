import { Navigate, Route, Routes } from 'react-router-dom'
import { useAuth } from '@console/state/auth'
import { LoginPage } from './pages/Login'
import { WorkbenchPage } from './pages/Workbench'

export function App() {
  const { user, ready } = useAuth()

  if (!ready) return <div className="boot" />

  return (
    <Routes>
      <Route path="/login" element={user ? <Navigate to="/" replace /> : <LoginPage />} />
      <Route path="/" element={user ? <WorkbenchPage /> : <Navigate to="/login" replace />} />
      {/* A conversation has an address: reloading, bookmarking and going Back all work, and a
          link to one can be handed to somebody. */}
      <Route
        path="/c/:conversationId"
        element={user ? <WorkbenchPage /> : <Navigate to="/login" replace />}
      />
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  )
}
