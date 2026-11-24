import { Navigate, Route, Routes, useParams } from 'react-router-dom'
import { useAuth } from '@console/state/auth'
import { FirstPasswordPage } from './pages/FirstPassword'
import { LoginPage } from './pages/Login'
import { RequireUser, Shell } from './pages/shell/Shell'
import { ChatPage } from './pages/chat/ChatPage'
import { DocsPage } from './pages/docs/DocsPage'
import { PresetsPage } from './pages/presets/PresetsPage'
import { DatasetsPage } from './pages/datasets/DatasetsPage'
import { DashboardPage } from './pages/dashboards/DashboardPage'
import { ExplorePage } from './pages/dashboards/ExplorePage'
import { AgentsPage } from './pages/agents/AgentsPage'
import { AgentEntry } from './pages/agents/AgentEntry'
import { SpaceSettingsPage } from './pages/space/SpaceSettingsPage'
import { SharedConversationPage } from './pages/shared/SharedConversationPage'
import { ConnectorsPage } from './pages/connectors/ConnectorsPage'
import { SchedulesPage } from './pages/schedules/SchedulesPage'
import { LegacyRedirect, SpaceHome, SpaceProvider, rememberedSpace, useSpace } from './state/space'

// Every address names a space first: `/s/me/...` is the person's own, `/s/<groupId>/...` is that
// group's. Which space you are in is not a filter on a page — it is what the page is, so it lives in
// the address, survives a reload, and can be linked to.
//
// The sections are routes, not flags: the shell draws the rail once and each address says which
// page fills the column beside it. A seventh section is a new route and a new icon, and nothing in
// the shell learns about it.
function PersonalConnectorsPage() {
  const space = useSpace()
  const { connectorId } = useParams()
  return space.personal
    ? <ConnectorsPage />
    : <Navigate to={`/s/me/connectors${connectorId ? `/${encodeURIComponent(connectorId)}` : ''}`} replace />
}

// An address somebody bookmarked before the roster moved. It lands where the roster lives now.
function MembersRedirect() {
  const space = useSpace()
  return <Navigate to={space.href('/settings')} replace />
}

function PersonalSchedulesPage() {
  const space = useSpace()
  const { taskId } = useParams()
  return space.personal
    ? <SchedulesPage />
    : <Navigate to={`/s/me/schedules${taskId ? `/${encodeURIComponent(taskId)}` : ''}`} replace />
}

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
      {/* A share is read by whoever holds the link: outside the door, and outside every space. */}
      <Route path="/shared/:token" element={<SharedConversationPage />} />
      <Route
        path="/login"
        element={user ? <Navigate to={`/s/${rememberedSpace()}`} replace /> : <LoginPage />}
      />
      <Route element={<RequireUser />}>
        <Route
          path="/s/:space"
          element={
            <SpaceProvider>
              <Shell />
            </SpaceProvider>
          }
        >
          {/* A conversation has an address: reloading, bookmarking and going Back all work. */}
          <Route index element={<ChatPage />} />
          <Route path="history" element={<ChatPage />} />
          <Route path="c/:conversationId" element={<ChatPage />} />
          {/* A page has an address too, and the tree beside it is the same sidebar. */}
          <Route path="doc" element={<DocsPage />} />
          <Route path="doc/:id" element={<DocsPage />} />
          {/* The datasets this space may ask. */}
          <Route path="datasets" element={<DatasetsPage />} />
          {/* A dashboard is a page of answers: the list, then one dashboard with its own address, then the
              workspace a panel is made in — a statement and the drawing it becomes. */}
          <Route path="dashboard" element={<DashboardPage />} />
          <Route path="dashboard/:id" element={<DashboardPage />} />
          <Route path="dashboard/:id/explore" element={<ExplorePage />} />
          <Route path="dashboard/:id/explore/:panelId" element={<ExplorePage />} />
          {/* A preset is edited where the list points at: `presets/:key`. */}
          <Route path="presets" element={<PresetsPage />} />
          <Route path="presets/:key" element={<PresetsPage />} />
          {/* The roster moved onto the space's own page; this keeps an old link working. */}
          <Route path="members" element={<MembersRedirect />} />
          {/* What this space is, and what it prefers. Personal spaces have no roster and are still
              a place with a preference, so the page is not group-only. */}
          <Route path="settings" element={<SpaceSettingsPage />} />
          {/* An agent is the same page in three states: the list, a blank editor, one editor. */}
          <Route path="agents" element={<AgentsPage />} />
          {/* `agents/new` is a value of the same parameter, not a route of its own: an address
              without a parameter hands the page no `agentId`, and the page then draws the list. */}
          <Route path="agents/:agentId" element={<AgentsPage />} />
          {/* An agent's own address: open it and you are back in the last thread with it. */}
          <Route path="a/:agentId" element={<AgentEntry />} />
          {/* Connectors belong to the signed-in owner, not the current group space. */}
          <Route path="connectors" element={<PersonalConnectorsPage />} />
          <Route path="connectors/:connectorId" element={<PersonalConnectorsPage />} />
          {/* A scheduled task runs as its owner too, so it lives in personal space as well. */}
          <Route path="schedules" element={<PersonalSchedulesPage />} />
          <Route path="schedules/:taskId" element={<PersonalSchedulesPage />} />
          {/* Inside a space that exists, an unknown section is the space's front page. */}
          <Route path="*" element={<SpaceHome />} />
        </Route>
      </Route>
      {/* An address from before spaces: the section is kept, the space is the last one used. */}
      <Route path="*" element={<LegacyRedirect />} />
    </Routes>
  )
}
