import { lazy, Suspense, useEffect } from 'react'
import type { ReactNode } from 'react'
import { Navigate, Route, Routes, useParams, useLocation, useNavigate } from 'react-router-dom'
import { SessionLoading, Spinner } from '@console/components/ui'
import { useAuth } from '@console/state/auth'
import { FirstPasswordPage } from './pages/FirstPassword'
import { LoginPage } from './pages/Login'
import { MCPConsent } from './pages/MCPConsent'
import { mcpConsentPage, takeMCPConsent } from './routing/mcpConsent'
import { RequireUser, Shell, safeReturnTo, useShell } from './pages/shell/Shell'
import { LegacyRedirect, SpaceHome, SpaceProvider, rememberedSpace, spaceHref, useSpace } from './state/space'

const ConversationHistoryPage = lazy(() => import('./pages/chat/ConversationHistory').then((module) => ({ default: module.ConversationHistoryPage })))
const ChatPage = lazy(() => import('./pages/chat/ChatPage').then((module) => ({ default: module.ChatPage })))
const DocsPage = lazy(() => import('./pages/docs/DocsPage').then((module) => ({ default: module.DocsPage })))
const HandbookPage = lazy(() => import('./pages/handbook/HandbookPage').then((module) => ({ default: module.HandbookPage })))
const LegacyPresetRoute = lazy(() => import('./pages/handbook/HandbookPage').then((module) => ({ default: module.LegacyPresetRoute })))
const DatasetSQLPage = lazy(() => import('./pages/datasets/DatasetSQLPage').then((module) => ({ default: module.DatasetSQLPage })))
const DatasetsPage = lazy(() => import('./pages/datasets/DatasetsPage').then((module) => ({ default: module.DatasetsPage })))
const DashboardPage = lazy(() => import('./pages/dashboards/board/DashboardPage').then((module) => ({ default: module.DashboardPage })))
const PrometheusExplorePage = lazy(() => import('./pages/dashboards/explore/PrometheusExplorePage').then((module) => ({ default: module.PrometheusExplorePage })))
const ExplorePage = lazy(() => import('./pages/dashboards/explore/ExplorePage').then((module) => ({ default: module.ExplorePage })))
const AgentsPage = lazy(() => import('./pages/agents/AgentsPage').then((module) => ({ default: module.AgentsPage })))
const AgentEntry = lazy(() => import('./pages/agents/AgentEntry').then((module) => ({ default: module.AgentEntry })))
const SpaceSettingsPage = lazy(() => import('./pages/space/SpaceSettingsPage').then((module) => ({ default: module.SpaceSettingsPage })))
const SpacePeoplePage = lazy(() => import('./pages/space/SpacePeoplePage'))
const SharedConversationPage = lazy(() => import('./pages/shared/SharedConversationPage').then((module) => ({ default: module.SharedConversationPage })))
const IntegrationsPage = lazy(() => import('./pages/integrations/IntegrationsPage').then((module) => ({ default: module.IntegrationsPage })))
const ExternalToolsPage = lazy(() => import('./pages/external-tools/ExternalToolsPage'))
const GuidePage = lazy(() => import('./help/GuidePage'))

function page(element: ReactNode) {
  return <Suspense fallback={<main className="wb-main"><div className="wb-blank" role="status"><Spinner /></div></main>}>{element}</Suspense>
}

// Every address names a space first: `/s/me/...` is the person's own, `/s/<groupRef>/...` is that
// group's. Which space you are in is not a filter on a page — it is what the page is, so it lives in
// the address, survives a reload, and can be linked to.
//
// The sections are routes, not flags: the shell draws the rail once and each address says which
// page fills the column beside it. A seventh section is a new route and a new icon, and nothing in
// the shell learns about it.
function ScopedIntegrationsPage({ legacy = false }: { legacy?: boolean }) {
  const space = useSpace()
  const location = useLocation()
  const { id } = useParams()
  if (!legacy) return page(<IntegrationsPage key={space.key} />)
  return <Navigate to={{
    pathname: space.href('/integrations/connections' + (id ? '/' + encodeURIComponent(id) : '')),
    search: location.search, hash: location.hash,
  }} state={location.state} replace />
}

function ScopedExternalToolsPage() {
  const space = useSpace()
  return page(<ExternalToolsPage key={space.key} />)
}

function DashboardExploreRoute({ prometheus = false }: { prometheus?: boolean }) {
  const { phone } = useShell()
  const space = useSpace()
  const { id = '' } = useParams()
  const location = useLocation()
  if (!phone) return page(prometheus ? <PrometheusExplorePage /> : <ExplorePage />)
  const params = new URLSearchParams(location.search)
  params.delete('section')
  return <Navigate replace to={{
    pathname: space.href(`/dashboard/${encodeURIComponent(id)}`),
    search: params.size ? `?${params}` : '',
    hash: location.hash,
  }} />
}

export function App() {
  const { user, ready, config } = useAuth()
  const location = useLocation()
  const navigate = useNavigate()

  useEffect(() => {
    if (!ready || !user || user.mustChangePassword) return
    const target = takeMCPConsent()
    if (target && location.pathname !== mcpConsentPage) void navigate(target, { replace: true })
  }, [ready, user, location.pathname, navigate])

  if (!ready) return <SessionLoading />

  // Handed a password by somebody else: nothing behind this door opens until it
  // is replaced, so the form is the whole app for now.
  if (user?.mustChangePassword && config?.mode === 'standalone') {
    return <FirstPasswordPage />
  }

  return (
    <Routes>
      {/* A share is read by whoever holds the link: outside the door, and outside every space. */}
      <Route path="/shared/:token" element={page(<SharedConversationPage />)} />
      <Route
        path="/login"
        element={user ? <Navigate to={safeReturnTo(location.search, spaceHref(rememberedSpace(user.id)))} replace /> : <LoginPage />}
      />
      <Route element={<RequireUser />}>
        <Route path={mcpConsentPage} element={<MCPConsent />} />
        <Route
          path="/s/:space"
          element={
            <SpaceProvider>
              <Shell />
            </SpaceProvider>
          }
        >
          {/* A conversation has an address: reloading, bookmarking and going Back all work. */}
          <Route index element={page(<ChatPage />)} />
          <Route path="history" element={page(<ConversationHistoryPage />)} />
          <Route path="help/:topic?" element={page(<GuidePage />)} />
          <Route path="c/:conversationId" element={page(<ChatPage />)} />
          {/* A page has an address too, and the tree beside it is the same sidebar. */}
          <Route path="doc" element={page(<DocsPage />)} />
          <Route path="doc/:id" element={page(<DocsPage />)} />
          {/* The datasets this space may ask. */}
          <Route path="datasets" element={page(<DatasetsPage />)} />
          <Route path="datasets/sql" element={page(<DatasetSQLPage />)} />
          <Route path="datasets/:id" element={page(<DatasetsPage />)} />
          {/* A dashboard is a page of answers: the list, then one dashboard with its own address, then the
              workspace a panel is made in — a statement and the drawing it becomes. */}
          <Route path="dashboard" element={page(<DashboardPage />)} />
          <Route path="dashboard/:id" element={page(<DashboardPage />)} />
          <Route path="dashboard/:id/explore" element={<DashboardExploreRoute />} />
          <Route path="dashboard/:id/explore/prometheus" element={<DashboardExploreRoute prometheus />} />
          <Route path="dashboard/:id/explore/prometheus/:panelId" element={<DashboardExploreRoute prometheus />} />
          <Route path="dashboard/:id/explore/:panelId" element={<DashboardExploreRoute />} />
          <Route path="handbook" element={page(<HandbookPage />)} />
          <Route path="handbook/:id" element={page(<HandbookPage />)} />
          <Route path="external-tools/:id?" element={<ScopedExternalToolsPage />} />
          <Route path="presets" element={page(<LegacyPresetRoute />)} />
          <Route path="presets/:key" element={page(<LegacyPresetRoute />)} />
          {/* The roster moved onto the space's own page; this keeps an old link working. */}
          <Route path="members" element={page(<SpacePeoplePage />)} />
          {/* What this space is, and what it prefers. Personal spaces have no roster and are still
              a place with a preference, so the page is not group-only. */}
          <Route path="settings" element={page(<SpaceSettingsPage />)} />
          {/* An agent is the same page in three states: the list, a blank editor, one editor. */}
          <Route path="agents" element={page(<AgentsPage />)} />
          {/* `agents/new` is a value of the same parameter, not a route of its own: an address
              without a parameter hands the page no `agentId`, and the page then draws the list. */}
          <Route path="agents/:agentId" element={page(<AgentsPage />)} />
          {/* An agent's own address: open it and you are back in the last thread with it. */}
          <Route path="a/:agentId" element={page(<AgentEntry />)} />
          <Route path="integrations/:tab?/:id?" element={<ScopedIntegrationsPage />} />
          <Route path="connectors/:id?" element={<ScopedIntegrationsPage legacy />} />
          {/* Inside a space that exists, an unknown section is the space's front page. */}
          <Route path="*" element={<SpaceHome />} />
        </Route>
      </Route>
      {/* An address from before spaces: the section is kept, the space is the last one used. */}
      <Route path="*" element={<LegacyRedirect />} />
    </Routes>
  )
}
