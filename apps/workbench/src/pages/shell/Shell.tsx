import { createContext, useContext, useEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode, RefObject } from 'react'
import { Navigate, Outlet, useLocation, useNavigate } from 'react-router-dom'
import { useI18n } from '@console/i18n'
import { useAuth } from '@console/state/auth'
import {
  DashboardIcon,
  ChevronLeftIcon,
  ChevronRightIcon,
  ClockIcon,
  ConnectorIcon,
  KeyIcon,
  NotePenIcon,
  SchemaIcon,
  PlusIcon,
  RobotIcon,
  SettingsIcon,
  WorkbenchIcon,
} from '@console/components/icons'
import { installPageTracking, pageChanged } from '@console/lib/analytics'
import { useSpace } from '../../state/space'
import { AccountMenu } from './AccountMenu'
import { SpaceSwitcher } from './SpaceSwitcher'

// The shell is the furniture: the sidebar and the account menu. It knows which section the address
// points at — that is what a navigator knows — and nothing about what any of them draw.
//
// There is one column of choices here, and it is the sidebar. A section's own list — conversations,
// a tree, agents — belongs to that section's page, drawn beside its content or summoned by it: a
// list that the shell swapped in and out on every click was a list nobody could form a habit around.
interface ShellValue {
  /** The sidebar itself: names beside the icons, or icons alone. */
  sidebarCollapsed: boolean
  toggleSidebar: () => void
  /** A screen too narrow to hold two columns: the sidebar goes, its choices move into the toolbar. */
  phone: boolean
  railHidden: boolean
  showRail: () => void
  /** On a phone the sidebar is a drawer: this is whether it is showing. */
  drawerOpen: boolean
  openDrawer: () => void
  closeDrawer: () => void
  shellRef: RefObject<HTMLDivElement | null>
  navRef: RefObject<HTMLDivElement | null>
  shellWidth: number
  /** The sidebar's width as laid out, which is not a constant: it folds and unfolds. */
  railWidth: number
  /** The artifacts column, widened to take the thread's place. Only a conversation has one. */
  artifactsExpanded: boolean
  setArtifactsExpanded: (expanded: boolean) => void
}

const ShellContext = createContext<ShellValue | null>(null)

type Section = 'chat' | 'docs' | 'dashboards' | 'presets' | 'datasets' | 'agents' | 'connectors' | 'schedules' | 'settings'

export function useShell(): ShellValue {
  const value = useContext(ShellContext)
  if (!value) throw new Error('useShell must be used inside the shell')
  return value
}

/** Everything behind the door. One guard, in one place, instead of one per route. */
export function RequireUser() {
  const { user, ready } = useAuth()
  if (!ready) return <div className="boot" />
  if (!user) return <Navigate to="/login" replace />
  return <Outlet />
}

export function Shell() {
  const { t } = useI18n()
  const navigate = useNavigate()
  const location = useLocation()
  const space = useSpace()

  const [sidebarCollapsed, setSidebarCollapsed] = useState(
    () => window.innerWidth < 1180 && window.innerWidth >= 768,
  )
  const [artifactsExpanded, setArtifactsExpanded] = useState(false)

  // What the browser reports about itself: the page is open, and for how long it is read. Started
  // here rather than in the app root so it only runs for somebody who is signed in.
  useEffect(() => installPageTracking(), [])
  useEffect(() => {
    pageChanged(location.pathname)
  }, [location.pathname])
  const shellRef = useRef<HTMLDivElement>(null)
  const navRef = useRef<HTMLDivElement>(null)

  const [phone, setPhone] = useState(() => window.innerWidth < 768)
  const [{ shellWidth, railWidth }, setSize] = useState(() => ({
    shellWidth: window.innerWidth,
    railWidth: window.innerWidth < 768 ? 52 : 0,
  }))
  useEffect(() => {
    const measure = () => {
      setPhone(window.innerWidth < 768)
      const next = {
        shellWidth: shellRef.current?.clientWidth ?? window.innerWidth,
        railWidth: navRef.current?.offsetWidth ?? 52,
      }
      setSize((current) => current.shellWidth === next.shellWidth && current.railWidth === next.railWidth ? current : next)
      shellRef.current?.style.setProperty('--wb-viewport-height', `${window.visualViewport?.height ?? window.innerHeight}px`)
    }
    const observer = new ResizeObserver(measure)
    if (shellRef.current) observer.observe(shellRef.current)
    if (navRef.current) observer.observe(navRef.current)
    measure()
    window.addEventListener('resize', measure)
    window.visualViewport?.addEventListener('resize', measure)
    return () => {
      observer.disconnect()
      window.removeEventListener('resize', measure)
      window.visualViewport?.removeEventListener('resize', measure)
    }
  }, [])

  const toggleSidebar = () => {
    if (!phone) setSidebarCollapsed((collapsed) => !collapsed)
  }
  // On a phone the drawer holds the full rail, labels and all: a column of icons at 52px is a
  // sidebar that neither fits nor goes away.
  const folded = phone ? false : sidebarCollapsed
  const [drawerOpen, setDrawerOpen] = useState(false)
  const railHidden = phone

  // An address is a space and a section: `/s/me/doc/42`. The shell reads only the part after the
  // space, which is why no section has to know which space it is being drawn in.
  const rest = location.pathname.slice(space.href().length) || '/'

  // Picking something in the drawer is the end of the drawer: it covers the page it just changed.
  useEffect(() => { setDrawerOpen(false) }, [location.pathname])
  useEffect(() => {
    if (!drawerOpen) return
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') setDrawerOpen(false) }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [drawerOpen])

  const go = (path: string) => navigate(space.href(path))

  const at = (root: string) => rest === root || rest.startsWith(root + '/')
  const section: Section = at('/doc')
    ? 'docs'
    : at('/dashboard')
      ? 'dashboards'
      : at('/presets')
      ? 'presets'
      : at('/settings') || at('/members')
        ? 'settings'
        : at('/agents')
          ? 'agents'
          : at('/datasets')
            ? 'datasets'
            : at('/connectors')
              ? 'connectors'
              : at('/schedules')
                ? 'schedules'
                : 'chat'

  // Connectors run with their owner's permissions and therefore live in personal space only.
  const sections: Array<{ path: string; section: Section; label: string; icon: ReactNode }> = [
    { path: '', section: 'chat', label: t('nav.workbench'), icon: <WorkbenchIcon size={18} /> },
    { path: '/doc', section: 'docs', label: t('docs.title'), icon: <NotePenIcon size={18} /> },
    { path: '/dashboard', section: 'dashboards', label: t('dashboards.title'), icon: <DashboardIcon size={18} /> },
    { path: '/presets', section: 'presets', label: t('presets.title'), icon: <KeyIcon size={18} /> },
    { path: '/datasets', section: 'datasets', label: t('nav.datasets'), icon: <SchemaIcon size={18} /> },
    { path: '/agents', section: 'agents', label: t('agents.title'), icon: <RobotIcon size={18} /> },
    ...(space.personal
      ? [
          { path: '/schedules', section: 'schedules' as Section, label: t('schedule.title'), icon: <ClockIcon size={18} /> },
          { path: '/connectors', section: 'connectors' as Section, label: t('connector.title'), icon: <ConnectorIcon size={18} /> },
        ]
      : [
          { path: '/settings', section: 'settings' as Section, label: t('spaces.settings'), icon: <SettingsIcon size={18} /> },
        ]),
  ]
  // Switching space stays in the section you were reading, unless this space has no such section.
  const keep = sections.find((one) => one.section === section)?.path ?? ''

  const value = useMemo<ShellValue>(
    () => ({
      sidebarCollapsed: folded,
      toggleSidebar,
      phone,
      railHidden,
      drawerOpen,
      openDrawer: () => setDrawerOpen(true),
      closeDrawer: () => setDrawerOpen(false),
      showRail: () => setSidebarCollapsed(false),
      shellRef,
      navRef,
      shellWidth,
      railWidth,
      artifactsExpanded,
      setArtifactsExpanded,
    }),
    [folded, phone, railHidden, drawerOpen, shellWidth, railWidth, artifactsExpanded],
  )

  return (
    <div
      className={`wb-shell${artifactsExpanded ? ' wb-artifacts-expanded' : ''}`}
      ref={shellRef}
    >
      <ShellContext.Provider value={value}>
        {/* The sidebar: which space, which section, and who is signed in. It is always there — on a
            phone as icons, which is still a place to go rather than a drawer to open. */}
        {railHidden && drawerOpen ? (
          <div className="wb-rail-scrim" role="presentation" onClick={() => setDrawerOpen(false)} />
        ) : null}
        <aside
          className={`wb-rail${folded ? ' wb-rail-collapsed' : ''}${railHidden ? ' wb-rail-drawer' : ''}${railHidden && drawerOpen ? ' wb-rail-drawer-open' : ''}`}
          ref={navRef}
        >
          <div className="wb-rail-head">
            <SpaceSwitcher keep={keep} collapsed={folded} />
          </div>
          <div className="wb-rail-divider" />
          <button
            type="button"
            className="wb-rail-item"
            aria-label={t('workbench.new')}
            title={folded ? t('workbench.new') : undefined}
            onClick={() => go('')}
          >
            <PlusIcon size={18} />
            {folded ? null : <span className="wb-rail-label">{t('workbench.new')}</span>}
          </button>
          <div className="wb-rail-divider" />
          <nav className="wb-rail-links">
            {sections.map((item) => (
              <button
                key={item.path}
                type="button"
                className={`wb-rail-item${section === item.section ? ' wb-rail-item-on' : ''}`}
                aria-current={section === item.section ? 'page' : undefined}
                title={folded ? item.label : undefined}
                onClick={() => go(item.path)}
              >
                {item.icon}
                {folded ? null : <span className="wb-rail-label">{item.label}</span>}
              </button>
            ))}
          </nav>
          {/* Folding is a change of width, not of height: the switch that folds it is down here, at
              the foot of the rail, so the head above stays one row of the same height either way and
              the list under it does not move when the rail narrows. */}
          <div className="wb-rail-bottom">
            <AccountMenu flat={folded} />
            {!phone ? (
              <button
                type="button"
                className="wb-rail-btn wb-rail-toggle"
                aria-label={folded ? t('nav.expandSidebar') : t('nav.collapseSidebar')}
                aria-expanded={!folded}
                title={folded ? t('nav.expandSidebar') : t('nav.collapseSidebar')}
                onClick={toggleSidebar}
              >
                {folded ? <ChevronRightIcon size={18} /> : <ChevronLeftIcon size={18} />}
              </button>
            ) : null}
          </div>
        </aside>
        <Outlet />
      </ShellContext.Provider>
    </div>
  )
}
