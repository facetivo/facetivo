import { Navigate, Route, Routes } from 'react-router-dom'
import { useAuth } from '@console/state/auth'
import { FirstPasswordPage } from './pages/FirstPassword'
import { LoginPage } from './pages/Login'
import { WorkbenchPage } from './pages/Workbench'

export function App() {
  const { user, ready, config } = useAuth()

  if (!ready) return <div className="boot" />

  // Handed a password by somebody else: nothing behind this door opens until it
  // is replaced, so the form is the whole app for now.
  if (user?.mustChangePassword && config?.mode === 'standalone') {
    return <FirstPasswordPage />
  }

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
      {/* An agent has an address too. The list, the blank editor for a new one and one agent's
          editor are the same page in three states, so the Back button means what it looks like. */}
      {/* A page has an address too, and the tree beside it is the same sidebar. */}
      <Route path="/doc" element={user ? <WorkbenchPage /> : <Navigate to="/login" replace />} />
      <Route
        path="/doc/:slug"
        element={user ? <WorkbenchPage /> : <Navigate to="/login" replace />}
      />
      <Route path="/agents" element={user ? <WorkbenchPage /> : <Navigate to="/login" replace />} />
      {/* A preset has an address for the same reason a page does: the list points at one, and the
          back button means what it looks like. */}
      <Route path="/presets" element={user ? <WorkbenchPage /> : <Navigate to="/login" replace />} />
      <Route
        path="/presets/:key"
        element={user ? <WorkbenchPage /> : <Navigate to="/login" replace />}
      />
      <Route
        path="/agents/new"
        element={user ? <WorkbenchPage /> : <Navigate to="/login" replace />}
      />
      <Route
        path="/agents/:agentId"
        element={user ? <WorkbenchPage /> : <Navigate to="/login" replace />}
      />
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  )
}
