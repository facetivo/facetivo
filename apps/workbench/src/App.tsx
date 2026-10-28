import { Navigate, Route, Routes } from 'react-router-dom'
import { useAuth } from '@console/state/auth'
import { FirstPasswordPage } from './pages/FirstPassword'
import { LoginPage } from './pages/Login'
import { RequireUser, Shell } from './pages/shell/Shell'
import { ChatPage } from './pages/chat/ChatPage'
import { DocsPage } from './pages/docs/DocsPage'
import { PresetsPage } from './pages/presets/PresetsPage'
import { DatasetsPage } from './pages/datasets/DatasetsPage'
import { AgentsPage } from './pages/agents/AgentsPage'
import { GroupsPage } from './pages/groups/GroupsPage'
import { ConnectorsPage } from './pages/connectors/ConnectorsPage'
import { SchedulesPage } from './pages/schedules/SchedulesPage'

// The sections are routes, not flags: the shell draws the rail once and each address says which
// page fills the column beside it. A fifth section is a new route and a new icon, and nothing in
// the shell learns about it.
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
      <Route element={<RequireUser />}>
        <Route element={<Shell />}>
          {/* A conversation has an address: reloading, bookmarking and going Back all work. */}
          <Route index element={<ChatPage />} />
          <Route path="/c/:conversationId" element={<ChatPage />} />
          {/* A page has an address too, and the tree beside it is the same sidebar. */}
          <Route path="/doc" element={<DocsPage />} />
          <Route path="/doc/:id" element={<DocsPage />} />
          {/* The catalogue of datasets this person may ask. */}
          <Route path="/datasets" element={<DatasetsPage />} />
          {/* A preset is edited where the list points at: `/presets/:key`. */}
          <Route path="/presets" element={<PresetsPage />} />
          <Route path="/presets/:key" element={<PresetsPage />} />
          {/* A group is a place work is shared into: its roster is the page. */}
          <Route path="/groups" element={<GroupsPage />} />
          <Route path="/groups/:groupId" element={<GroupsPage />} />
          {/* An agent is the same page in three states: the list, a blank editor, one editor. */}
          <Route path="/agents" element={<AgentsPage />} />
          {/* `/agents/new` is a value of the same parameter, not a route of its own: an address
              without a parameter hands the page no `agentId`, and the page then draws the list. */}
          <Route path="/agents/:agentId" element={<AgentsPage />} />
          <Route path="/connectors" element={<ConnectorsPage />} />
          <Route path="/connectors/:connectorId" element={<ConnectorsPage />} />
          <Route path="/schedules" element={<SchedulesPage />} />
          <Route path="/schedules/:scheduleId" element={<SchedulesPage />} />
        </Route>
      </Route>
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  )
}
