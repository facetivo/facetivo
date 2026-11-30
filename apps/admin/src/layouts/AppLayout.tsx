import { useCallback, useEffect, useState } from 'react'
import { matchPath, NavLink, Outlet, useLocation, useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { cn, Avatar, IconButton, Menu } from '@console/components/ui'
import { RoleBadge } from '../components/RoleBadge'
import {
  NotePenIcon,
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

export function AppLayout() {
  const { user, logout, config, can } = useAuth()
  const { theme, toggle } = useTheme()
  const { t, locale, setLocale } = useI18n()
  const location = useLocation()
  const navigate = useNavigate()
  const health = useQuery({ queryKey: ['health'], queryFn: api.health, staleTime: 60_000 })


  const [collapsed, setCollapsed] = useState(() => {
    const stored = localStorage.getItem(STORAGE_KEY)
    return stored === null ? true : stored === 'true'
  })
  const [mobileNavOpen, setMobileNavOpen] = useState(false)

  const toggleSidebar = useCallback(() => {
    setCollapsed((value) => {
      localStorage.setItem(STORAGE_KEY, String(!value))
      return !value
    })
  }, [])

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'b') {
        event.preventDefault()
        toggleSidebar()
      }
    }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [toggleSidebar])

  useEffect(() => {
    setMobileNavOpen(false)
  }, [location.pathname])

  if (!user) return null

  const groups = navigation.map((group) => ({
    ...group,
    items: group.items.filter((item) => !item.needs || can(item.needs)),
  }))
  const active = navItems.find((item) => location.pathname.startsWith(item.to))
  const title = t(matchPath('/datasources/:dataSourceId/sql', location.pathname) ? 'sql.adminTitle' : active?.key ?? 'nav.overview')
  const nextLocale = locales[(locales.indexOf(locale) + 1) % locales.length]

  const signOut = () => {
    logout()
    navigate('/login', { replace: true })
  }

  return (
    <div className="app-shell">
      <aside
        className={cn('sidebar', collapsed && 'sidebar-collapsed', mobileNavOpen && 'sidebar-open')}
        aria-label={t('app.panel')}
      >
        <div className="brand">
          <span className="brand-mark" aria-hidden="true">
            <BrandMark size={20} />
          </span>
          <span className="brand-text">
            <span className="brand-name">Facetivo</span>
          </span>
        </div>

        <nav className="nav" aria-label={t('nav.overview')}>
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
                    title={collapsed ? t(item.key) : undefined}
                  >
                    <span className="nav-icon">{item.icon}</span>
                    {collapsed ? null : <span className="nav-label">{t(item.key)}</span>}
                  </NavLink>
                )
              })}
            </div>
          ))}
        </nav>

        <button
          type="button"
          className="sidebar-collapse"
          onClick={toggleSidebar}
          aria-label={collapsed ? t('layout.expandSidebar') : t('layout.collapseSidebar')}
          title={collapsed ? t('layout.expandSidebarHint') : t('layout.collapseSidebarHint')}
        >
          {collapsed ? <ArrowRightIcon size={15} /> : <ArrowLeftIcon size={15} />}
        </button>
      </aside>

      {mobileNavOpen ? (
        <button
          type="button"
          className="sidebar-scrim"
          aria-label={t('app.toggleNav')}
          onClick={() => setMobileNavOpen(false)}
        />
      ) : null}

      <div className="main">
        <header className="topbar">
          <div className="topbar-left">
            <button
              className="mobile-nav-toggle"
              aria-label={t('app.toggleNav')}
              onClick={() => setMobileNavOpen((value) => !value)}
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
                        onSelect: () => navigate('/password'),
                      },
                    ]
                  : []),
                {
                  label: t('layout.signOut'),
                  icon: <LogOutIcon size={14} />,
                  onSelect: signOut,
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
