import { createContext, useContext, useEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode, RefObject } from 'react'
import { Navigate, Outlet, useLocation, useNavigate } from 'react-router-dom'
import { Menu } from '@console/components/ui'
import { Avatar } from '@console/components/ui'
import { useAuth } from '@console/state/auth'
import { useI18n } from '@console/i18n'
import { useTheme } from '@console/state/theme'
import type { ThemeChoice } from '@console/state/theme'
import {
  ChevronLeftIcon,
  ChevronRightIcon,
  ConnectorIcon,
  ClockIcon,
  KeyIcon,
  LogOutIcon,
  NotePenIcon,
  SchemaIcon,
  PlusIcon,
  RobotIcon,
  UsersIcon,
  WorkbenchIcon,
} from '@console/components/icons'
import { useSpace } from '../../state/space'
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
  /** A screen too narrow to hold two columns: the sidebar stays, the labels go. */
  phone: boolean
  /** A phone with the sidebar put away, to let the work have the whole screen. */
  railHidden: boolean
  showRail: () => void
  shellRef: RefObject<HTMLDivElement | null>
  navRef: RefObject<HTMLDivElement | null>
  shellWidth: number
  /** The sidebar's width as laid out, which is not a constant: it folds and unfolds. */
  railWidth: number
  /** The artifacts column, widened to take the thread's place. Only a conversation has one. */
  artifactsExpanded: boolean
  setArtifactsExpanded: (expanded: boolean) => void
  /**
   * A section with unsaved work asks the shell to let it answer first. The sidebar is outside every
   * page, so a page cannot intercept a button it does not draw — this is how it can.
   */
  setLeaveGate: (gate: ((next: string) => boolean) | null) => void
}

const ShellContext = createContext<ShellValue | null>(null)

type Section = 'chat' | 'docs' | 'presets' | 'datasets' | 'agents' | 'members' | 'connectors' | 'schedules'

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
  const { user, logout } = useAuth()
  const { choice: themeChoice, setChoice: setThemeChoice } = useTheme()
  const { locale, setLocale } = useI18n()
  const navigate = useNavigate()
  const location = useLocation()
  const space = useSpace()

  // Folded on arrival where a column of names would cost too much of the page: three columns need
  // about 1180 to be worth drawing, and below that the sidebar gives up its names rather than its
  // place. A phone arrives with it open — 52px of icons is the map of where you are — but it can be
  // put away, which is the one thing a phone can do with it that a wider screen cannot.
  const [sidebarCollapsed, setSidebarCollapsed] = useState(
    () => window.innerWidth < 1180 && window.innerWidth >= 768,
  )
  const [artifactsExpanded, setArtifactsExpanded] = useState(false)
  const [leaveGate, setLeaveGate] = useState<((next: string) => boolean) | null>(null)
  const shellRef = useRef<HTMLDivElement>(null)
  const navRef = useRef<HTMLDivElement>(null)

  // Measured rather than assumed: the composer and the artifacts column are sized against what is
  // actually on screen, and a window that was resized is not the window this rendered against.
  const shellWidth = shellRef.current?.clientWidth ?? window.innerWidth
  const railWidth = navRef.current?.offsetWidth ?? 0

  const [phone, setPhone] = useState(() => window.innerWidth < 768)
  useEffect(() => {
    const measure = () => setPhone(window.innerWidth < 768)
    window.addEventListener('resize', measure)
    return () => window.removeEventListener('resize', measure)
  }, [])

  const toggleSidebar = () => setSidebarCollapsed((collapsed) => !collapsed)
  // A phone has no room for names: the icons stay, and nothing slides over the page.
  const folded = sidebarCollapsed || phone
  // On a phone the same switch means something else: not "drop the names" — there are none — but
  // "put the whole rail away", which is what a 338px screen asks for once somebody is reading.
  const railHidden = phone && sidebarCollapsed

  // An address is a space and a section: `/s/me/doc/42`. The shell reads only the part after the
  // space, which is why no section has to know which space it is being drawn in.
  const rest = location.pathname.slice(space.href().length) || '/'

  // Every way out of a section goes through here, so a page that is holding unsaved work hears
  // about it whichever button was pressed.
  const go = (path: string) => {
    const target = space.href(path)
    if (leaveGate && !leaveGate(target)) return
    navigate(target)
  }

  const at = (root: string) => rest === root || rest.startsWith(root + '/')
  const section: Section = at('/doc')
    ? 'docs'
    : at('/presets')
      ? 'presets'
      : at('/members')
        ? 'members'
        : at('/agents')
          ? 'agents'
          : at('/datasets')
            ? 'datasets'
            : at('/connectors')
              ? 'connectors'
              : at('/schedules')
                ? 'schedules'
                : 'chat'

  // Connectors and schedules run with their owner's permissions in personal space.
  const sections: Array<{ path: string; section: Section; label: string; icon: ReactNode }> = [
    { path: '', section: 'chat', label: t('nav.workbench'), icon: <WorkbenchIcon size={18} /> },
    { path: '/doc', section: 'docs', label: t('docs.title'), icon: <NotePenIcon size={18} /> },
    { path: '/presets', section: 'presets', label: t('presets.title'), icon: <KeyIcon size={18} /> },
    { path: '/datasets', section: 'datasets', label: t('nav.datasets'), icon: <SchemaIcon size={18} /> },
    { path: '/agents', section: 'agents', label: t('agents.title'), icon: <RobotIcon size={18} /> },
    ...(space.personal
      ? [
          { path: '/connectors', section: 'connectors' as Section, label: t('connector.title'), icon: <ConnectorIcon size={18} /> },
          { path: '/schedules', section: 'schedules' as Section, label: t('schedule.title'), icon: <ClockIcon size={18} /> },
        ]
      : [
          {
            path: '/members',
            section: 'members' as Section,
            label: t('spaces.members'),
            icon: <UsersIcon size={18} />,
          },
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
      showRail: () => setSidebarCollapsed(false),
      shellRef,
      navRef,
      shellWidth,
      railWidth,
      artifactsExpanded,
      setArtifactsExpanded,
      setLeaveGate,
    }),
    [folded, phone, railHidden, shellWidth, railWidth, artifactsExpanded],
  )

  const accountMenu = (flat: boolean) =>
    user ? (
      <Menu
        label={t('layout.accountMenu')}
        panelWidth={232}
        trigger={
          <span className="wb-rail-account">
            <Avatar name={user.name} size={28} plain />
            {flat ? null : <span className="wb-rail-account-name">{user.name}</span>}
          </span>
        }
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
      className={`wb-shell${artifactsExpanded ? ' wb-artifacts-expanded' : ''}`}
      ref={shellRef}
    >
      <ShellContext.Provider value={value}>
        {/* The sidebar: which space, which section, and who is signed in. It is always there — on a
            phone as icons, which is still a place to go rather than a drawer to open. */}
        <aside
          className={`wb-rail${folded ? ' wb-rail-collapsed' : ''}${railHidden ? ' wb-rail-hidden' : ''}`}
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
            {accountMenu(folded)}
            {phone ? (
              <button
                type="button"
                className="wb-rail-btn wb-rail-toggle"
                aria-label={t('nav.collapseSidebar')}
                title={t('nav.collapseSidebar')}
                onClick={() => setSidebarCollapsed(true)}
              >
                <ChevronLeftIcon size={18} />
              </button>
            ) : (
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
            )}
          </div>
        </aside>
        <Outlet />
      </ShellContext.Provider>
    </div>
  )
}
