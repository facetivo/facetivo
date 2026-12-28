import { useCallback, useEffect, useRef, useState } from 'react'
import { matchPath, NavLink, Outlet, useLocation, useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { cn, Avatar, IconButton, Menu } from '@console/components/ui'
import { PanelResize, useContainerWidth, useLayoutColumn, usePanelResize } from '@console/components/PanelResize'
import { IconHints } from '@console/components/IconHints'
import { UserGuideLink } from '@console/components/UserGuideLink'
import { RoleBadge } from '../components/RoleBadge'
import {
  BookOpenIcon,
  BrandMark,
  ClockIcon,
  CloseIcon,
  CodeIcon,
  DatabaseIcon,
  GlobeIcon,
  KeyIcon,
  LogOutIcon,
  MenuIcon,
  MoonIcon,
  OverviewIcon,
  PanelLeftIcon,
  ProviderIcon,
  PulseIcon,
  RolesIcon,
  SchemaIcon,
  SettingsIcon,
  SunIcon,
  UsersIcon,
} from '@console/components/icons'
import type { CSSProperties, ReactNode } from 'react'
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
  needs?: string | string[]
}

const navigation: { label: MessageKey | null; items: NavEntry[] }[] = [
  {
    label: null,
    items: [
      { to: '/overview', key: 'nav.overview', icon: <OverviewIcon size={16} /> },
      // How the product is used is its own axis, so its own grant: whoever runs the product for its
      // users reads this without being able to change a dataset.
      { to: '/insights', key: 'nav.insights', icon: <PulseIcon size={16} />, needs: ['analytics:read', 'analytics:people'] },
    ],
  },
  {
    label: 'nav.platform',
    items: [
      { to: '/users', key: 'nav.users', icon: <UsersIcon size={16} /> },
      { to: '/access', key: 'nav.access', icon: <RolesIcon size={16} /> },
      { to: '/audit', key: 'nav.audit', icon: <ClockIcon size={16} /> },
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
      { to: '/prometheus', key: 'nav.prometheus', icon: <PulseIcon size={16} />,
        needs: ['query', 'create', 'update', 'delete', 'test'].map((action) => `data:datasources:${action}`) },
      { to: '/datasets', key: 'nav.datasets', icon: <SchemaIcon size={16} /> },
      { to: '/query-log', key: 'nav.queryLog', icon: <CodeIcon size={16} />, needs: ['data:datasets:update', 'data:datasources:update'] },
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
    try {
      return localStorage.getItem(STORAGE_KEY) === 'true'
    } catch {
      return false
    }
  })
  const [mobile, setMobile] = useState(() => window.matchMedia(MOBILE_NAV).matches)
  const [navigationOpen, setNavigationOpen] = useState(false)
  const [signingOut, setSigningOut] = useState(false)
  const navRef = useRef<HTMLElement>(null)
  const navTrigger = useRef<HTMLButtonElement>(null)
  const navClose = useRef<HTMLButtonElement>(null)
  const mobileNavOpen = mobile && navigationOpen
  const desktopCollapsed = !mobile && collapsed
  const shell = useContainerWidth<HTMLDivElement>()
  // The expanded sidebar keeps its icons centred on the collapsed rail.
  const column = useLayoutColumn()
  const railWidth = column ? Math.ceil(48 / column) * column : 48
  const navigationResize = usePanelResize({
    storageKey: 'facetivo.admin.width.navigation', availableWidth: shell.width,
    initialWidth: 216, minWidth: railWidth + 118, maxWidth: 360, contentMinWidth: 640,
  })

  const toggleSidebar = useCallback(() => setCollapsed((value) => !value), [])

  useEffect(() => {
    try {
      localStorage.setItem(STORAGE_KEY, String(collapsed))
    } catch {
      // The sidebar still works when the browser blocks storage.
    }
  }, [collapsed])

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
      if (event.defaultPrevented || event.repeat || mobile) return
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
    const close = navClose.current
    close?.focus({ preventScroll: true })
    const onKey = (event: KeyboardEvent) => {
      if (event.defaultPrevented || !nav?.contains(document.activeElement)) return
      if (event.key === 'Escape') {
        event.preventDefault()
        setNavigationOpen(false)
      } else if (event.key === 'Tab') {
        const links = nav.querySelectorAll<HTMLAnchorElement>('a[href]')
        const last = links[links.length - 1] ?? close
        const boundary = event.shiftKey ? close : last
        if (document.activeElement === boundary) {
          event.preventDefault()
          const target = event.shiftKey ? last : close
          target?.focus()
        }
      }
    }
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('keydown', onKey)
      if (trigger?.getClientRects().length) trigger.focus({ preventScroll: true })
    }
  }, [mobileNavOpen])

  if (!user) return null

  const groups = navigation.map((group) => ({
    ...group,
    items: group.items.filter((item) => !item.needs || [item.needs].flat().some((permission) => can(permission))),
  })).filter((group) => group.items.length > 0)
  const active = navItems.find((item) => matchPath({ path: item.to, end: false }, location.pathname))
  const title = t(matchPath('/help/:topic?', location.pathname) ? 'guide.admin'
    : matchPath('/datasources/:dataSourceId/sql', location.pathname) ? 'sql.adminTitle' : active?.key ?? 'nav.overview')
  const nextLocale = locales[(locales.indexOf(locale) + 1) % locales.length]
  const toggleLabel = t(collapsed ? 'layout.expandSidebar' : 'layout.collapseSidebar')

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
    <IconHints><div ref={shell.ref} className="app-shell">
      <a className="btn btn-primary admin-skip-link" href="#admin-main" inert={mobileNavOpen}
        onClick={(event) => {
          event.preventDefault()
          document.getElementById('admin-main')?.focus()
        }}>{t('workbench.skipToContent')}</a>
      <aside
        id="admin-navigation"
        ref={navRef}
        style={mobile ? undefined : { '--sidebar-expanded': `${navigationResize.width}px` } as CSSProperties}
        data-resizing={navigationResize.resizing || undefined}
        className={cn('sidebar', collapsed && 'sidebar-collapsed', mobileNavOpen && 'sidebar-open')}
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
          <span className="admin-brand sidebar-label">
            <span className="brand-name">Facetivo</span>
            <span className="brand-sub">{t('app.panel')}</span>
          </span>
          {mobile ? <IconButton ref={navClose} type="button" className="sidebar-mobile-close" label={t('common.close')}
            onClick={() => setNavigationOpen(false)}><CloseIcon size={16} /></IconButton> : null}
        </div>

        <nav id="admin-navigation-links" className="nav" aria-label={t('app.primaryNav')}>
          {groups.map((group) => (
            <div className="nav-group" key={group.label ?? 'root'}
              role={group.label ? 'group' : undefined} aria-label={group.label ? t(group.label) : undefined}>
              {group.label ? <div className="nav-group-heading" aria-hidden="true">
                <span className="nav-group-label sidebar-label">{t(group.label)}</span>
              </div> : null}
              {group.items.map((item) => (
                <NavLink
                  key={item.to}
                  to={item.to}
                  className={({ isActive }) => cn('nav-item', isActive && 'nav-item-active')}
                  title={desktopCollapsed ? t(item.key) : undefined}
                  onClick={() => setNavigationOpen(false)}
                >
                  <span className="nav-icon">{item.icon}</span>
                  <span className="nav-label sidebar-label">{t(item.key)}</span>
                </NavLink>
              ))}
            </div>
          ))}
        </nav>

        <div className="sidebar-footer">
          <button
            type="button"
            className="nav-item sidebar-collapse"
            aria-controls="admin-navigation-links"
            aria-expanded={!collapsed}
            aria-keyshortcuts="Control+B Meta+B"
            title={t(collapsed ? 'layout.expandSidebarHint' : 'layout.collapseSidebarHint')}
            onClick={toggleSidebar}
          >
            <span className="nav-icon"><PanelLeftIcon size={16} /></span>
            <span className="nav-label sidebar-label">{toggleLabel}</span>
          </button>
        </div>
      </aside>
      {!mobile && !collapsed ? <PanelResize resize={navigationResize} controls="admin-navigation"
        label={t('workbench.layout.resizePanel', { name: t('workbench.layout.navigation') })} /> : null}

      <button
        type="button"
        className={cn('sidebar-scrim', mobileNavOpen && 'sidebar-scrim-visible')}
        tabIndex={-1}
        aria-hidden="true"
        onClick={() => setNavigationOpen(false)}
      />

      <div className="main" inert={mobileNavOpen}>
        <header className="topbar">
          <div className="topbar-left">
            <IconButton
              ref={navTrigger}
              type="button"
              className="mobile-nav-toggle"
              label={t('app.toggleNav')}
              aria-expanded={mobileNavOpen}
              aria-controls="admin-navigation"
              onClick={() => setNavigationOpen(true)}
            >
              <MenuIcon size={17} />
            </IconButton>
            <h1 className="topbar-title">{title}</h1>
          </div>
          <div className="topbar-right">
            <span className="env-pill admin-environment" title={t('app.apiStatus')} role="status" data-unhealthy={health.isError || undefined}>
              <span className={cn('env-dot', health.isError && 'env-dot-down', health.isPending && 'env-dot-pending')} aria-hidden="true" />
              {health.isError ? t('dashboard.unreachable') : health.data?.env ?? t('app.connecting')}
            </span>
            {!mobile ? <>
              <RoleBadge role={user.role} />
              <button type="button" className="locale-switch" aria-label={t('layout.language')}
                title={t('layout.language')} onClick={() => setLocale(nextLocale)}>
                {catalogs[nextLocale].name}
              </button>
              <IconButton label={theme === 'dark' ? t('layout.themeLight') : t('layout.themeDark')} onClick={toggle}>
                {theme === 'dark' ? <SunIcon size={16} /> : <MoonIcon size={16} />}
              </IconButton>
              <UserGuideLink href="/help" title={t('guide.admin')} />
            </> : null}
            <Menu
              label={t('layout.accountMenu')}
              trigger={<Avatar name={user.name} size={26} plain />}
              header={
                <>
                  <p className="menu-panel-header-name">{user.name}</p>
                  <p className="menu-panel-header-meta">{user.email || `@${user.username}`}</p>
                  {mobile ? <div className="admin-account-role"><RoleBadge role={user.role} /></div> : null}
                </>
              }
              items={[
                ...(mobile ? [
                  { label: `${t('layout.language')} · ${catalogs[nextLocale].name}`, icon: <GlobeIcon size={14} />, onSelect: () => setLocale(nextLocale) },
                  { label: theme === 'dark' ? t('layout.themeLight') : t('layout.themeDark'), icon: theme === 'dark' ? <SunIcon size={14} /> : <MoonIcon size={14} />, onSelect: toggle },
                  { label: t('guide.admin'), icon: <BookOpenIcon size={14} />, onSelect: () => navigate('/help') },
                ] : []),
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

        <main id="admin-main" className="content" tabIndex={-1}>
          <Outlet />
        </main>
      </div>
    </div></IconHints>
  )
}
