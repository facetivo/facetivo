import { createContext, useContext, useEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode, RefObject } from 'react'
import { Navigate, Outlet, useLocation, useNavigate } from 'react-router-dom'
import { Menu } from '@console/components/ui'
import { MenuIcon } from '@console/components/icons'
import { Avatar } from '@console/components/ui'
import { useAuth } from '@console/state/auth'
import { useI18n } from '@console/i18n'
import { useTheme } from '@console/state/theme'
import type { ThemeChoice } from '@console/state/theme'
import {
  ChevronLeftIcon,
  ChevronRightIcon,
  ClockIcon,
  ConnectorIcon,
  KeyIcon,
  LogOutIcon,
  NotePenIcon,
  SchemaIcon,
  PlusIcon,
  RobotIcon,
  UsersIcon,
  WorkbenchIcon,
} from '@console/components/icons'

// The shell is the furniture: the rail, the account menu, and the two measurements everything else
// is laid out against. It knows which section the address points at — that is what a navigator
// knows — and nothing about what any of them draw.
interface ShellValue {
  navCollapsed: boolean
  toggleNav: () => void
  phone: boolean
  navSheet: boolean
  setNavSheet: (open: boolean) => void
  setNavCollapsed: (collapsed: boolean) => void
  shellRef: RefObject<HTMLDivElement | null>
  navRef: RefObject<HTMLDivElement | null>
  shellWidth: number
  navWidth: number
  /** The artifacts column, widened to take the thread's place. Only a conversation has one. */
  artifactsExpanded: boolean
  setArtifactsExpanded: (expanded: boolean) => void
  /**
   * A section with unsaved work asks the shell to let it answer first. The rail is outside every
   * page, so a page cannot intercept a button it does not draw — this is how it can.
   */
  setLeaveGate: (gate: ((next: string) => boolean) | null) => void
}

const ShellContext = createContext<ShellValue | null>(null)

export function useShell(): ShellValue {
  const value = useContext(ShellContext)
  if (!value) throw new Error('useShell must be used inside the shell')
  return value
}

/**
 * The way into the navigation on a phone, where the rail is not there. A page puts it in the header it
 * already has — there is no second bar: the header is the bar.
 */
export function PhoneMenuButton({ floating = false }: { floating?: boolean }) {
  const { t } = useI18n()
  const { navSheet, setNavSheet, phone } = useShell()
  if (!phone) return null
  return (
    <button
      type="button"
      className={floating ? 'wb-rail-btn wb-phone-menu' : 'wb-rail-btn'}
      aria-label={t('workbench.expandNav')}
      aria-expanded={navSheet}
      onClick={() => setNavSheet(!navSheet)}
    >
      <MenuIcon size={18} />
    </button>
  )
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
  const { user, logout } = useAuth()
  const { choice: themeChoice, setChoice: setThemeChoice } = useTheme()
  const { locale, setLocale } = useI18n()
  const navigate = useNavigate()
  const location = useLocation()

  const [navCollapsed, setNavCollapsed] = useState(() => window.innerWidth < 768)
  const [artifactsExpanded, setArtifactsExpanded] = useState(false)
  const [leaveGate, setLeaveGate] = useState<((next: string) => boolean) | null>(null)
  const shellRef = useRef<HTMLDivElement>(null)
  const navRef = useRef<HTMLDivElement>(null)

  // Measured rather than assumed: the composer and the artifacts column are sized against what is
  // actually on screen, and a window that was resized is not the window this rendered against.
  const shellWidth = shellRef.current?.clientWidth ?? window.innerWidth
  const navWidth = navRef.current?.offsetWidth ?? 0

  // A phone is measured, not assumed: the drawer is not a column there, it lies over the thread.
  const [phone, setPhone] = useState(() => window.innerWidth < 768)
  useEffect(() => {
    const measure = () => setPhone(window.innerWidth < 768)
    window.addEventListener('resize', measure)
    return () => window.removeEventListener('resize', measure)
  }, [])

  // The rail's own list, for the phone that has no rail. The page's own panel (a thread list, a tree)
  // stays where it was: this sheet is the sections, which is all the rail ever was.
  const [navSheet, setNavSheetState] = useState(false)
  const setNavSheet = (open: boolean) => {
    if (open) setNavCollapsed(true)
    setNavSheetState(open)
  }

  // One overlay at a time: the section sheet and a page's own panel are both drawers from the left.
  const toggleNav = () => {
    setNavSheet(false)
    setNavCollapsed((collapsed) => !collapsed)
  }

  // A detail is not a list: once a document, a preset or a group is opened, its panel has done its job
  // and would otherwise lie over the thing that was just chosen.
  useEffect(() => {
    if (!phone) return
    const roots = ['/', '/doc', '/presets', '/groups', '/agents', '/datasets', '/schedules', '/connectors']
    if (!roots.includes(location.pathname)) setNavCollapsed(true)
  }, [phone, location.pathname])

  // Every way out of a section goes through here, so a page that is holding unsaved work hears
  // about it whichever button was pressed.
  // A section is chosen together with its list: on a phone the sheet is the way in, and landing on a
  // section with its own empty state — one more tap to see what is in it — is the drawer twice.
  const go = (path: string, options?: { openList?: boolean }) => {
    if (leaveGate && !leaveGate(path)) return
    navigate(path)
    if (phone) setNavCollapsed(!options?.openList)
  }

  const at = (root: string) => location.pathname === root || location.pathname.startsWith(root + '/')
  const section: 'chat' | 'docs' | 'presets' | 'groups' | 'agents' | 'datasets' | 'schedules' | 'connectors' = at('/doc')
    ? 'docs'
    : at('/presets')
      ? 'presets'
      : at('/groups')
        ? 'groups'
        : at('/agents')
          ? 'agents'
          : at('/datasets')
            ? 'datasets'
            : at('/schedules')
              ? 'schedules'
              : at('/connectors')
                ? 'connectors'
                : 'chat'

  const value = useMemo<ShellValue>(
    () => ({
      navCollapsed,
      toggleNav,
      phone,
      navSheet,
      setNavSheet,
      setNavCollapsed,
      shellRef,
      navRef,
      shellWidth,
      navWidth,
      artifactsExpanded,
      setArtifactsExpanded,
      setLeaveGate,
    }),
    [navCollapsed, shellWidth, navWidth, artifactsExpanded],
  )

  const accountMenu = user ? (
    <Menu
      label={t('layout.accountMenu')}
      panelWidth={232}
      trigger={<Avatar name={user.name} size={28} plain />}
      header={
        <>
          <p className="menu-panel-header-name">{user.name}</p>
          <p className="menu-panel-header-meta">{user.email || `@${user.username}`}</p>
        </>
      }
      selects={[
        {
          label: t('layout.language'),
          value: locale,
          options: [
            { value: 'zh', label: '中文' },
            { value: 'en', label: 'English' },
          ],
          onChange: (next) => setLocale(next as typeof locale),
        },
        {
          label: t('layout.appearance'),
          value: themeChoice,
          options: [
            { value: 'light', label: t('layout.themeLight') },
            { value: 'dark', label: t('layout.themeDark') },
          ],
          onChange: (next) => setThemeChoice(next as ThemeChoice),
        },
      ]}
      items={[
        {
          label: t('layout.signOut'),
          icon: <LogOutIcon size={14} />,
          onSelect: () => logout(),
        },
      ]}
    />
  ) : null

  return (
    <div
      className={`wb-shell${navCollapsed ? ' wb-shell-collapsed' : ''}${
        artifactsExpanded ? ' wb-artifacts-expanded' : ''
      }`}
      ref={shellRef}
    >
      <ShellContext.Provider value={value}>
        {/* On a phone the drawer lies over the thread; this is the way back out of it that does not
            need aiming at a 32px button. */}
        {phone && !navCollapsed ? (
          <div className="wb-scrim" role="presentation" onClick={toggleNav} />
        ) : null}
        {/* The rail, as a list: the same six destinations, on the screen that has no rail. */}
        {phone && navSheet ? (
          <>
            <div className="wb-scrim" role="presentation" onClick={() => setNavSheet(false)} />
            <nav className="wb-nav-sheet" aria-label={t('workbench.expandNav')}>
              {[
                { path: '/', label: t('nav.workbench'), icon: <WorkbenchIcon size={18} />, at: 'chat' },
                { path: '/doc', label: t('docs.title'), icon: <NotePenIcon size={18} />, at: 'docs' },
                { path: '/presets', label: t('presets.title'), icon: <KeyIcon size={18} />, at: 'presets' },
                { path: '/datasets', label: t('nav.datasets'), icon: <SchemaIcon size={18} />, at: 'datasets' },
                { path: '/groups', label: t('groups.title'), icon: <UsersIcon size={18} />, at: 'groups' },
                { path: '/agents', label: t('agents.title'), icon: <RobotIcon size={18} />, at: 'agents' },
                { path: '/schedules', label: t('schedule.title'), icon: <ClockIcon size={18} />, at: 'schedules' },
                { path: '/connectors', label: t('connector.title'), icon: <ConnectorIcon size={18} />, at: 'connectors' },
              ].map((item) => (
                <button
                  key={item.path}
                  type="button"
                  className={`wb-nav-sheet-row${section === item.at ? ' wb-nav-sheet-row-active' : ''}`}
                  aria-current={section === item.at ? 'page' : undefined}
                  onClick={() => {
                    setNavSheet(false)
                    go(item.path, { openList: true })
                  }}
                >
                  {item.icon}
                  <span>{item.label}</span>
                </button>
              ))}
              {/* Language, appearance and signing out lived at the foot of the rail. On a phone the
                  rail is gone, so they live at the foot of the sheet. */}
              <div className="wb-nav-sheet-footer">{accountMenu}</div>
            </nav>
          </>
        ) : null}
        <div className="wb-rail" ref={navRef}>
          <button
            type="button"
            className="wb-rail-btn"
            aria-label={navCollapsed ? t('workbench.expandNav') : t('workbench.collapseNav')}
            aria-expanded={!navCollapsed}
            onClick={toggleNav}
          >
            {navCollapsed ? <ChevronRightIcon size={18} /> : <ChevronLeftIcon size={18} />}
          </button>
          <button
            type="button"
            className="wb-rail-btn"
            aria-label={t('workbench.new')}
            onClick={() => go('/')}
          >
            <PlusIcon size={18} />
          </button>
          <div className="wb-rail-divider" />
          <div className="wb-rail-links">
            <button
              type="button"
              className="wb-rail-btn"
              aria-label={t('nav.workbench')}
              aria-pressed={section === 'chat'}
              onClick={() => go('/')}
            >
              <WorkbenchIcon size={18} />
            </button>
            <button
              type="button"
              className="wb-rail-btn"
              aria-label={t('docs.title')}
              aria-pressed={section === 'docs'}
              onClick={() => go('/doc')}
            >
              <NotePenIcon size={18} />
            </button>
            <button
              type="button"
              className="wb-rail-btn"
              aria-label={t('presets.title')}
              aria-pressed={section === 'presets'}
              onClick={() => go('/presets')}
            >
              <KeyIcon size={18} />
            </button>
            <button
              type="button"
              className="wb-rail-btn"
              aria-label={t('nav.datasets')}
              aria-pressed={section === 'datasets'}
              onClick={() => go('/datasets')}
            >
              <SchemaIcon size={18} />
            </button>
            <button
              type="button"
              className="wb-rail-btn"
              aria-label={t('groups.title')}
              aria-pressed={section === 'groups'}
              onClick={() => go('/groups')}
            >
              <UsersIcon size={18} />
            </button>
            <button
              type="button"
              className="wb-rail-btn"
              aria-label={t('agents.title')}
              aria-pressed={section === 'agents'}
              onClick={() => go('/agents')}
            >
              <RobotIcon size={18} />
            </button>
            <button type="button" className="wb-rail-btn" aria-label={t('schedule.title')}
              aria-pressed={section === 'schedules'} onClick={() => go('/schedules')}>
              <ClockIcon size={18} />
            </button>
            <button type="button" className="wb-rail-btn" aria-label={t('connector.title')}
              aria-pressed={section === 'connectors'} onClick={() => go('/connectors')}>
              <ConnectorIcon size={18} />
            </button>
          </div>
          <div className="wb-rail-bottom">
            {accountMenu}
          </div>
        </div>
        <Outlet />
      </ShellContext.Provider>
    </div>
  )
}

/** Shared props every section's header needs, so a panel and its main agree on one button. */
export type SectionShellProps = { children?: ReactNode }
