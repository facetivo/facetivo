import { useCallback, useEffect, useState } from 'react'
import { matchPath, NavLink, Outlet, useLocation, useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { cn, Avatar, IconButton, Menu } from '@console/components/ui'
import { PanelResize, useContainerWidth, useLayoutColumn, usePanelResize } from '@console/components/PanelResize'
import { useNavigationDrawer } from '@console/components/useNavigationDrawer'
import { AppearanceControls } from '@console/components/AppearanceControls'
import { NavigationGroup } from '@console/components/NavigationGroup'
import { IconHints } from '@console/components/IconHints'
import { UserGuideLink } from '@console/components/UserGuideLink'
import { RoleBadge } from '../components/RoleBadge'
import {
  BookOpenIcon,
  BrandMark,
  ClockIcon,
  CloseIcon,
  QueryLogIcon,
  DashboardIcon,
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
  TableIcon,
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
      { to: '/overview', key: 'nav.overview', icon: <OverviewIcon size={18} /> },
      // How the product is used is its own axis, so its own grant: whoever runs the product for its
      // users reads this without being able to change a dataset.
      { to: '/insights', key: 'nav.insights', icon: <DashboardIcon size={18} />, needs: ['analytics:read', 'analytics:people'] },
    ],
  },
  {
    label: 'nav.platform',
    items: [
      { to: '/users', key: 'nav.users', icon: <UsersIcon size={18} /> },
      { to: '/access', key: 'nav.access', icon: <RolesIcon size={18} /> },
      { to: '/audit', key: 'nav.audit', icon: <ClockIcon size={18} /> },
      { to: '/settings', key: 'nav.settings', icon: <SettingsIcon size={18} />, needs: 'platform:settings:update' },
    ],
  },
  {
    label: 'nav.modelsAndData',
    items: [
      { to: '/providers', key: 'nav.providers', icon: <ProviderIcon size={18} /> },
      { to: '/datasources', key: 'nav.datasources', icon: <DatabaseIcon size={18} /> },
      { to: '/prometheus', key: 'nav.prometheus', icon: <PulseIcon size={18} />,
        needs: ['query', 'create', 'update', 'delete', 'test'].map((action) => `data:datasources:${action}`) },
      { to: '/datasets', key: 'nav.datasets', icon: <TableIcon size={18} /> },
      { to: '/query-log', key: 'nav.queryLog', icon: <QueryLogIcon size={18} />, needs: ['data:datasets:update', 'data:datasources:update'] },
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
  const [signingOut, setSigningOut] = useState(false)
  const { navRef, triggerRef: navTrigger, open: mobileNavOpen, openDrawer, closeDrawer } = useNavigationDrawer(mobile, 'admin-main')
  const desktopCollapsed = !mobile && collapsed
  const shell = useContainerWidth<HTMLDivElement>()
  // Reserve enough room for labels at the narrowest resizable width.
  const column = useLayoutColumn()
  const railWidth = column ? Math.ceil(48 / column) * column : 48
  const navigationResize = usePanelResize({
    storageKey: 'facetivo.admin.width.navigation', availableWidth: shell.width,
    initialWidth: 232, minWidth: railWidth + 128, maxWidth: 360, contentMinWidth: 640,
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
    const resized = () => setMobile(media.matches)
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
        data-nav-collapsed={desktopCollapsed || undefined}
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
            <BrandMark size={30} />
          </span>
          <span className="admin-brand brand-text sidebar-label">
            <span className="brand-name">Facetivo</span>
            <span className="brand-sub">{t('app.panel')}</span>
          </span>
          {mobile ? <IconButton type="button" className="sidebar-mobile-close" label={t('common.close')}
            onClick={closeDrawer}><CloseIcon size={18} /></IconButton> : null}
        </div>

        <nav id="admin-navigation-links" className="nav" aria-label={t('app.primaryNav')}>
          {groups.map((group) => (
            <NavigationGroup key={group.label ?? 'root'} label={group.label ? t(group.label) : undefined}>
              {group.items.map((item) => (
                <NavLink
                  key={item.to}
                  to={item.to}
                  className="nav-item"
                  data-icon-hint={desktopCollapsed ? t(item.key) : undefined}
                >
                  <span className="nav-icon">{item.icon}</span>
                  <span className="nav-label sidebar-label">{t(item.key)}</span>
                </NavLink>
              ))}
            </NavigationGroup>
          ))}
        </nav>

        <div className="sidebar-footer">
          <button
            type="button"
            className="nav-item sidebar-collapse"
            aria-controls="admin-navigation-links"
            aria-expanded={!collapsed}
            aria-keyshortcuts="Control+B Meta+B"
            data-icon-hint={desktopCollapsed ? t('layout.expandSidebarHint') : undefined}
            title={desktopCollapsed ? undefined : t('layout.collapseSidebarHint')}
            onClick={toggleSidebar}
          >
            <span className="nav-icon"><PanelLeftIcon size={18} /></span>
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
        onClick={closeDrawer}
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
              onClick={openDrawer}
            >
              <MenuIcon size={17} />
            </IconButton>
            <h1 className="topbar-title">{title}</h1>
          </div>
          <div className="topbar-right">
            <span className="env-pill admin-environment" data-icon-hint={t('app.apiStatus')} role="status" data-unhealthy={health.isError || undefined}>
              <span className={cn('env-dot', health.isError && 'env-dot-down', health.isPending && 'env-dot-pending')} aria-hidden="true" />
              {health.isError ? t('dashboard.unreachable') : health.data?.env ?? t('app.connecting')}
            </span>
            {!mobile ? <>
              <AppearanceControls theme={theme} toggleTheme={toggle} />
              <UserGuideLink href="/help" title={t('guide.admin')} />
            </> : null}
            <Menu
              label={t('layout.accountMenu')}
              panelWidth={224}
              trigger={<Avatar name={user.name} size={32} plain />}
              header={
                <>
                  <p className="menu-panel-header-name">{user.name}</p>
                  <p className="menu-panel-header-meta">{user.email || `@${user.username}`}</p>
                  <div className="admin-account-role"><RoleBadge role={user.role} /></div>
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
