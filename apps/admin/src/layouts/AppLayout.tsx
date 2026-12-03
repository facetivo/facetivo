import { useCallback, useEffect, useRef, useState } from 'react'
import { matchPath, NavLink, Outlet, useLocation, useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { cn, Avatar, IconButton, Menu } from '@console/components/ui'
import { RoleBadge } from '../components/RoleBadge'
import {
  NotePenIcon,
  SettingsIcon,
  SchemaIcon,
  AccessIcon,
  ArrowLeftIcon,
  ArrowRightIcon,
  KeyIcon,
  LogOutIcon,
  MoonIcon,
  OverviewIcon,
  PulseIcon,
  ProviderIcon,
  BrandMark,
  CloseIcon,
  DatabaseIcon,
  SunIcon,
  UsersIcon,
} from '@console/components/icons'
import type { ReactNode } from 'react'
import { useI18n } from '@console/i18n'
import type { MessageKey } from '@console/i18n/locales'
import { catalogs, locales } from '@console/i18n/locales'
import { useTheme } from '../lib/theme'
import { adminApi as api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'
import { authDestination } from '../lib/auth-navigation'

// Grouped by domain, matching the permission prefixes: what the console shows and
// what the API authorizes use the same words.
interface NavEntry {
  to: string
  key: MessageKey
  icon: ReactNode
  /** The capability the page behind it needs: an entry nobody may open is an entry nobody needs. */
  needs?: string
}

const navigation: { label: MessageKey | null; items: NavEntry[] }[] = [
  {
    label: null,
    items: [
      { to: '/overview', key: 'nav.overview', icon: <OverviewIcon size={16} /> },
      // How the product is used is its own axis, so its own grant: whoever runs the product for its
      // users reads this without being able to change a dataset.
      { to: '/insights', key: 'nav.insights', icon: <PulseIcon size={16} />, needs: 'analytics:read' },
    ],
  },
  {
    label: 'nav.platform',
    items: [
      { to: '/users', key: 'nav.users', icon: <UsersIcon size={16} /> },
      { to: '/access', key: 'nav.access', icon: <AccessIcon size={16} /> },
      { to: '/audit', key: 'nav.audit', icon: <AccessIcon size={16} /> },
      { to: '/settings', key: 'nav.settings', icon: <SettingsIcon size={16} />, needs: 'platform:settings:update' },
    ],
  },
  {
    label: 'nav.ai',
    items: [
      { to: '/providers', key: 'nav.providers', icon: <ProviderIcon size={16} /> },
    ],
  },
  {
    label: 'nav.data',
    items: [
      { to: '/datasources', key: 'nav.datasources', icon: <DatabaseIcon size={16} /> },
      { to: '/datasets', key: 'nav.datasets', icon: <SchemaIcon size={16} /> },
      { to: '/query-log', key: 'nav.queryLog', icon: <NotePenIcon size={16} /> },
    ],
  },
]

const navItems = navigation.flatMap((group) => group.items)

const STORAGE_KEY = 'facetivo.sidebar-collapsed'
const MOBILE_NAV = '(max-width: 900px)'

export function AppLayout() {
  const { user, logout, config, can } = useAuth()
  const { theme, toggle } = useTheme()
  const { t, locale, setLocale, errorText } = useI18n()
  const { push } = useToast()
  const location = useLocation()
  const navigate = useNavigate()
  const health = useQuery({ queryKey: ['health'], queryFn: api.health, staleTime: 60_000 })


  const [collapsed, setCollapsed] = useState(() => {
    const stored = localStorage.getItem(STORAGE_KEY)
    return stored === null ? true : stored === 'true'
  })
  const [mobile, setMobile] = useState(() => window.matchMedia(MOBILE_NAV).matches)
  const [navigationOpen, setNavigationOpen] = useState(false)
  const [signingOut, setSigningOut] = useState(false)
  const navRef = useRef<HTMLElement>(null)
  const navTrigger = useRef<HTMLButtonElement>(null)
  const navClose = useRef<HTMLButtonElement>(null)
  const mobileNavOpen = mobile && navigationOpen
  const desktopCollapsed = !mobile && collapsed

  const toggleSidebar = useCallback(() => {
    setCollapsed((value) => {
      localStorage.setItem(STORAGE_KEY, String(!value))
      return !value
    })
  }, [])

  useEffect(() => {
    const media = window.matchMedia(MOBILE_NAV)
    const resized = () => {
      setMobile(media.matches)
      if (!media.matches) setNavigationOpen(false)
    }
    media.addEventListener('change', resized)
    return () => media.removeEventListener('change', resized)
  }, [])

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented || mobile) return
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'b') {
        event.preventDefault()
        toggleSidebar()
      }
    }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [mobile, toggleSidebar])

  useEffect(() => {
    setNavigationOpen(false)
  }, [location.pathname])

  useEffect(() => {
    if (!mobileNavOpen) return
    const nav = navRef.current
    const trigger = navTrigger.current
    navClose.current?.focus()
    const onKey = (event: KeyboardEvent) => {
      if (event.defaultPrevented || !nav?.contains(document.activeElement)) return
      if (event.key === 'Escape') {
        event.preventDefault()
        setNavigationOpen(false)
      } else if (event.key === 'Tab') {
        const controls = nav.querySelectorAll<HTMLElement>('button:not([hidden]):not(:disabled), a[href]')
        const boundary = event.shiftKey ? controls[0] : controls[controls.length - 1]
        if (document.activeElement === boundary) {
          event.preventDefault()
          ;(event.shiftKey ? controls[controls.length - 1] : controls[0])?.focus()
        }
      }
    }
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('keydown', onKey)
      if (trigger?.getClientRects().length) trigger.focus()
    }
  }, [mobileNavOpen])

  if (!user) return null

  const groups = navigation.map((group) => ({
    ...group,
    items: group.items.filter((item) => !item.needs || can(item.needs)),
  }))
  const active = navItems.find((item) => location.pathname.startsWith(item.to))
  const title = t(matchPath('/datasources/:dataSourceId/sql', location.pathname) ? 'sql.adminTitle' : active?.key ?? 'nav.overview')
  const nextLocale = locales[(locales.indexOf(locale) + 1) % locales.length]

  const signOut = async () => {
    if (signingOut) return
    setSigningOut(true)
    try {
      await logout()
      if (config?.mode === 'standalone' || !config?.logoutUrl) navigate('/login', { replace: true })
    } catch (error) {
      push('error', t('common.failed'), errorText(error))
    } finally {
      setSigningOut(false)
    }
  }

  return (
    <div className="app-shell">
      <aside
        id="admin-navigation"
        ref={navRef}
        className={cn('sidebar', desktopCollapsed && 'sidebar-collapsed', mobileNavOpen && 'sidebar-open')}
        role={mobileNavOpen ? 'dialog' : undefined}
        aria-modal={mobileNavOpen || undefined}
        aria-hidden={mobile && !mobileNavOpen || undefined}
        inert={mobile && !mobileNavOpen}
        aria-label={t('app.panel')}
      >
        <div className="brand">
          <span className="brand-mark" aria-hidden="true">
            <BrandMark size={20} />
          </span>
          <span className="brand-text">
            <span className="brand-name">Facetivo</span>
          </span>
          {mobile ? <IconButton ref={navClose} type="button" className="sidebar-mobile-close" label={t('common.close')}
            onClick={() => setNavigationOpen(false)}><CloseIcon size={16} /></IconButton> : null}
        </div>

        <nav className="nav" aria-label={t('app.primaryNav')}>
          {groups.map((group) => (
            <div className="nav-group" key={group.label ?? 'root'}>
              {group.label ? <span className="nav-group-label">{t(group.label)}</span> : null}
              {group.items.map((item) => {
                const isActive = location.pathname.startsWith(item.to)
                return (
                  <NavLink
                    key={item.to}
                    to={item.to}
                    className={cn('nav-item', isActive && 'nav-item-active')}
                    aria-label={desktopCollapsed ? t(item.key) : undefined}
                    title={desktopCollapsed ? t(item.key) : undefined}
                    onClick={() => setNavigationOpen(false)}
                  >
                    <span className="nav-icon">{item.icon}</span>
                    {desktopCollapsed ? null : <span className="nav-label">{t(item.key)}</span>}
                  </NavLink>
                )
              })}
            </div>
          ))}
        </nav>

        {!mobile ? <button
          type="button"
          className="sidebar-collapse"
          onClick={toggleSidebar}
          aria-label={collapsed ? t('layout.expandSidebar') : t('layout.collapseSidebar')}
          title={collapsed ? t('layout.expandSidebarHint') : t('layout.collapseSidebarHint')}
        >
          {collapsed ? <ArrowRightIcon size={15} /> : <ArrowLeftIcon size={15} />}
        </button> : null}
      </aside>

      {mobileNavOpen ? (
        <button
          type="button"
          className="sidebar-scrim"
          tabIndex={-1}
          aria-hidden="true"
          onClick={() => setNavigationOpen(false)}
        />
      ) : null}

      <div className="main" inert={mobileNavOpen}>
        <header className="topbar">
          <div className="topbar-left">
            <button
              ref={navTrigger}
              type="button"
              className="mobile-nav-toggle"
              aria-label={t('app.toggleNav')}
              aria-expanded={mobileNavOpen}
              aria-controls="admin-navigation"
              onClick={() => setNavigationOpen(true)}
            >
              <span />
              <span />
              <span />
            </button>
            <h1 className="topbar-title">{title}</h1>
          </div>
          <div className="topbar-right">
            <span className="env-pill" title={t('app.apiStatus')}>
              <span className={cn('env-dot', health.isError && 'env-dot-down')} />
              {health.data ? health.data.env : t('app.connecting')}
            </span>
            <RoleBadge role={user.role} />
            <button
              type="button"
              className="locale-switch"
              aria-label={t('layout.language')}
              title={t('layout.language')}
              onClick={() => setLocale(nextLocale)}
            >
              {catalogs[nextLocale].name}
            </button>
            <IconButton
              label={theme === 'dark' ? t('layout.themeLight') : t('layout.themeDark')}
              onClick={toggle}
            >
              {theme === 'dark' ? <SunIcon size={16} /> : <MoonIcon size={16} />}
            </IconButton>
            <Menu
              label={t('layout.accountMenu')}
              trigger={<Avatar name={user.name} size={26} plain />}
              header={
                <>
                  <p className="menu-panel-header-name">{user.name}</p>
                  <p className="menu-panel-header-meta">{user.email || `@${user.username}`}</p>
                </>
              }
              items={[
                // A password can only be changed where it is the way in.
                ...(config?.mode === 'standalone'
                  ? [
                      {
                        label: t('layout.changePassword'),
                        icon: <KeyIcon size={14} />,
                        onSelect: () => navigate(authDestination('/password', location)),
                      },
                    ]
                  : []),
                {
                  label: t('layout.signOut'),
                  icon: <LogOutIcon size={14} />,
                  disabled: signingOut,
                  onSelect: () => { void signOut() },
                },
              ]}
            />
          </div>
        </header>

        <main className="content">
          <Outlet />
        </main>
      </div>
    </div>
  )
}
