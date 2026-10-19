import { useCallback, useEffect, useState } from 'react'
import { NavLink, Outlet, useLocation, useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { cn, Avatar, IconButton } from '../components/ui'
import {
  ArrowLeftIcon,
  ArrowRightIcon,
  GroupsIcon,
  LogOutIcon,
  MoonIcon,
  OverviewIcon,
  RolesIcon,
  BrandMark,
  SunIcon,
  UsersIcon,
} from '../components/icons'
import { useI18n } from '../i18n'
import { useTheme } from '../lib/theme'
import { api } from '../lib/api'
import { useAuth } from '../state/auth'

const navigation = [
  { to: '/overview', key: 'nav.overview', icon: <OverviewIcon size={16} /> },
  { to: '/users', key: 'nav.users', icon: <UsersIcon size={16} /> },
  { to: '/groups', key: 'nav.groups', icon: <GroupsIcon size={16} /> },
  { to: '/roles', key: 'nav.roles', icon: <RolesIcon size={16} /> },
] as const

const STORAGE_KEY = 'facetivo.sidebar-collapsed'

export function AppLayout() {
  const { user, logout } = useAuth()
  const { theme, toggle } = useTheme()
  const { t, locale, setLocale, roleLabel } = useI18n()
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

  const active = navigation.find((item) => location.pathname.startsWith(item.to))
  const title = t(active?.key ?? 'nav.overview')

  const signOut = async () => {
    await logout()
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

        <nav className="nav" aria-label={t('app.primaryNav')}>
          {navigation.map((item) => {
            const label = t(item.key)
            return (
              <NavLink
                key={item.to}
                to={item.to}
                title={collapsed ? label : undefined}
                aria-label={collapsed ? label : undefined}
                className={({ isActive }) => cn('nav-item', isActive && 'nav-item-active')}
              >
                {item.icon}
                <span className="nav-label">{label}</span>
              </NavLink>
            )
          })}
        </nav>

        <div className="sidebar-footer">
          <div
            className="user-card"
            title={collapsed ? user.name : undefined}
            aria-label={collapsed ? user.name : undefined}
          >
            <Avatar name={user.name} size={30} plain />
            <div className="user-card-text">
              <p className="user-card-name">{user.name}</p>
              <p className="user-card-role">{user.email || `@${user.username}`}</p>
            </div>
          </div>
        </div>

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

      {mobileNavOpen ? <div className="sidebar-scrim" onClick={() => setMobileNavOpen(false)} /> : null}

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
            <span className="badge badge-role-member">{roleLabel(user.role)}</span>
            <button
              type="button"
              className="locale-switch"
              aria-label={t('layout.language')}
              title={t('layout.language')}
              onClick={() => setLocale(locale === 'en' ? 'zh' : 'en')}
            >
              {locale === 'en' ? '中文' : 'EN'}
            </button>
            <IconButton
              label={theme === 'dark' ? t('layout.themeLight') : t('layout.themeDark')}
              onClick={toggle}
            >
              {theme === 'dark' ? <SunIcon size={16} /> : <MoonIcon size={16} />}
            </IconButton>
            <IconButton label={t('layout.signOut')} onClick={signOut}>
              <LogOutIcon size={16} />
            </IconButton>
          </div>
        </header>

        <main className="content">
          <Outlet />
        </main>
      </div>
    </div>
  )
}
