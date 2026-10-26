import { createContext, useContext, useMemo, useRef, useState } from 'react'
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
  ClockIcon,
  ConnectorIcon,
  KeyIcon,
  LogOutIcon,
  NotePenIcon,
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

  const toggleNav = () => setNavCollapsed((collapsed) => !collapsed)

  // Every way out of a section goes through here, so a page that is holding unsaved work hears
  // about it whichever button was pressed.
  const go = (path: string) => {
    if (leaveGate && !leaveGate(path)) return
    navigate(path)
  }

  const at = (root: string) => location.pathname === root || location.pathname.startsWith(root + '/')
  const section: 'chat' | 'docs' | 'presets' | 'groups' | 'agents' | 'schedules' | 'connectors' = at('/doc')
    ? 'docs'
    : at('/presets')
      ? 'presets'
      : at('/groups')
        ? 'groups'
        : at('/agents')
          ? 'agents'
          : at('/schedules')
            ? 'schedules'
            : at('/connectors')
              ? 'connectors'
              : 'chat'

  const value = useMemo<ShellValue>(
    () => ({
      navCollapsed,
      toggleNav,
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

  return (
    <div
      className={`wb-shell${navCollapsed ? ' wb-shell-collapsed' : ''}${
        artifactsExpanded ? ' wb-artifacts-expanded' : ''
      }`}
      ref={shellRef}
    >
      <ShellContext.Provider value={value}>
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
            {user ? (
              <Menu
                label={t('layout.accountMenu')}
                panelWidth={232}
                trigger={<Avatar name={user.name} size={28} plain />}
                header={
                  <>
                    <p className="menu-panel-header-name">{user.name}</p>
                    <p className="menu-panel-header-meta">
                      {user.email || `@${user.username}`}
                    </p>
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
            ) : null}
          </div>
        </div>
        <Outlet />
      </ShellContext.Provider>
    </div>
  )
}

/** Shared props every section's header needs, so a panel and its main agree on one button. */
export type SectionShellProps = { children?: ReactNode }
