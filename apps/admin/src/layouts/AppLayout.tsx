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
import { roleLabel } from '../lib/format'
import { useTheme } from '../lib/theme'
import { api } from '../lib/api'
import { useAuth } from '../state/auth'

const navigation = [
  { to: '/overview', label: 'Overview', icon: <OverviewIcon size={16} /> },
  { to: '/users', label: 'Users', icon: <UsersIcon size={16} /> },
  { to: '/groups', label: 'Groups', icon: <GroupsIcon size={16} /> },
  { to: '/roles', label: 'Roles', icon: <RolesIcon size={16} /> },
]

const STORAGE_KEY = 'facetivo.sidebar-collapsed'

export function AppLayout() {
  const { user, logout } = useAuth()
  const { theme, toggle } = useTheme()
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
  const title = active?.label ?? 'Overview'

  const signOut = async () => {
    await logout()
    navigate('/login', { replace: true })
  }

  return (
    <div className="app-shell">
      <aside
        className={cn('sidebar', collapsed && 'sidebar-collapsed', mobileNavOpen && 'sidebar-open')}
        aria-label="Admin panel"
      >
        <div className="brand">
          <span className="brand-mark" aria-hidden="true">
            <BrandMark size={20} />
          </span>
          <span className="brand-text">
            <span className="brand-name">Facetivo</span>
          </span>
        </div>

        <nav className="nav" aria-label="Primary">
          {navigation.map((item) => (
            <NavLink
              key={item.to}
              to={item.to}
              title={collapsed ? item.label : undefined}
              aria-label={collapsed ? item.label : undefined}
              className={({ isActive }) => cn('nav-item', isActive && 'nav-item-active')}
            >
              {item.icon}
              <span className="nav-label">{item.label}</span>
            </NavLink>
          ))}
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
          aria-label={collapsed ? 'Expand sidebar' : 'Collapse sidebar'}
          title={`${collapsed ? 'Expand' : 'Collapse'} sidebar (⌘B)`}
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
              aria-label="Toggle navigation"
              onClick={() => setMobileNavOpen((value) => !value)}
            >
              <span />
              <span />
              <span />
            </button>
            <h1 className="topbar-title">{title}</h1>
          </div>
          <div className="topbar-right">
            <span className="env-pill" title="API status">
              <span className={cn('env-dot', health.isError && 'env-dot-down')} />
              {health.data ? health.data.env : 'connecting'}
            </span>
            <span className="badge badge-role-member" title={roleLabel[user.role]}>
              {roleLabel[user.role]}
            </span>
            <IconButton
              label={theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme'}
              onClick={toggle}
            >
              {theme === 'dark' ? <SunIcon size={16} /> : <MoonIcon size={16} />}
            </IconButton>
            <IconButton label="Sign out" onClick={signOut}>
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
