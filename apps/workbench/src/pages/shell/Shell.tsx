import { createContext, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode, RefObject } from 'react'
import { Link, Navigate, Outlet, useLocation } from 'react-router-dom'
import { useI18n } from '@console/i18n'
import { useTheme } from '@console/state/theme'
import { IconHints } from '@console/components/IconHints'
import { NavigationGroup } from '@console/components/NavigationGroup'
import { useNavigationDrawer } from '@console/components/useNavigationDrawer'
import { AppearanceControls } from '@console/components/AppearanceControls'
import { useAuth } from '@console/state/auth'
import { SessionLoading } from '@console/components/ui'
import { UserGuideLink } from '@console/components/UserGuideLink'
import {
  BookOpenIcon, BrandMark, WorkflowIcon, DashboardIcon, DocumentIcon, PanelLeftIcon,
  TableIcon, RobotIcon, SettingsIcon, WorkbenchIcon, UsersIcon, MenuIcon, CloseIcon,
  WrenchIcon,
} from '@console/components/icons'
import { installPageTracking, pageChanged } from '@console/lib/analytics'
import { rememberedSpace, spaceHref, useSpace } from '../../state/space'
import { workspaceURLWithUUIDs } from '../../routing/workspaceUrl'
import type { MessageKey } from '@console/i18n/locales/en'
import { AccountMenu } from './AccountMenu'
import { ConversationSearch } from './ConversationSearch'
import { SpaceSwitcher } from './SpaceSwitcher'
import { WorkbenchBrand } from '../../components/WorkbenchBrand'

interface ShellValue {
  sidebarCollapsed: boolean
  toggleSidebar: () => void
  phone: boolean
  railHidden: boolean
  showRail: () => void
  drawerOpen: boolean
  openDrawer: () => void
  closeDrawer: () => void
  shellRef: RefObject<HTMLDivElement | null>
  navRef: RefObject<HTMLElement | null>
  shellWidth: number
  railWidth: number
  artifactsExpanded: boolean
  setArtifactsExpanded: (expanded: boolean) => void
}

const ShellContext = createContext<ShellValue | null>(null)
type Section = 'chat' | 'history' | 'help' | 'docs' | 'dashboards' | 'handbook' | 'datasets' | 'external-tools' | 'agents' | 'settings' | 'members' | 'integrations'

interface NavItem {
  path: string
  section: Section
  label: MessageKey
  icon: ReactNode
  scope?: 'personal' | 'group'
}

const navGroups: { label?: MessageKey; items: NavItem[]; footer?: boolean }[] = [
  { items: [
    { path: '', section: 'chat', label: 'nav.conversations', icon: <WorkbenchIcon size={18} /> },
    { path: '/dashboard', section: 'dashboards', label: 'dashboards.title', icon: <DashboardIcon size={18} /> },
    { path: '/doc', section: 'docs', label: 'docs.title', icon: <DocumentIcon size={18} /> },
  ] },
  { label: 'nav.resources', items: [
    { path: '/datasets', section: 'datasets', label: 'nav.datasets', icon: <TableIcon size={18} /> },
    { path: '/handbook', section: 'handbook', label: 'handbook.title', icon: <BookOpenIcon size={18} /> },
    { path: '/external-tools', section: 'external-tools', label: 'externalTools.title', icon: <WrenchIcon size={18} /> },
  ] },
  { label: 'nav.automation', items: [
    { path: '/agents', section: 'agents', label: 'agents.title', icon: <RobotIcon size={18} /> },
    { path: '/integrations', section: 'integrations', label: 'integrations.title', icon: <WorkflowIcon size={18} /> },
  ] },
  { footer: true, items: [
    { path: '/settings', section: 'settings', label: 'spaces.settings', icon: <SettingsIcon size={18} />, scope: 'group' },
  ] },
]
const sections = navGroups.flatMap((group) => group.items)

export function sectionFor(path: string): Section {
  const normalized = path.replace(/\/+$/, '')
  if (normalized === '/history') return 'history'
  if (normalized === '/help' || normalized.startsWith('/help/')) return 'help'
  if (normalized === '/presets' || normalized.startsWith('/presets/')) return 'handbook'
  if (normalized === '/members') return 'members'
  if (normalized === '/connectors' || normalized.startsWith('/connectors/')) return 'integrations'
  return sections.find((one) => one.path && (normalized === one.path || normalized.startsWith(one.path + '/')))?.section ?? 'chat'
}

export function spaceSectionPath(section: Section, personal: boolean): string {
  if (section === 'history') return '/history'
  if (section === 'help') return '/help'
  if (section === 'members') return personal ? '' : '/members'
  const item = sections.find((one) => one.section === section)
  return item && inSpace(item, personal) ? item.path : ''
}

function inSpace(item: NavItem, personal: boolean) {
  return !item.scope || item.scope === (personal ? 'personal' : 'group')
}

export function useShell(): ShellValue {
  const value = useContext(ShellContext)
  if (!value) throw new Error('useShell must be used inside the shell')
  return value
}

export function safeReturnTo(search: string, fallback: string): string {
  const target = new URLSearchParams(search).get('returnTo')
  return target && target.startsWith('/') && !target.startsWith('//') && !target.includes('\\') &&
    target.startsWith('/s/') ? target : fallback
}

export function RequireUser() {
  const { user, ready } = useAuth()
  const location = useLocation()
  if (!ready) return <SessionLoading />
  if (!user) return <Navigate to={`/login?${new URLSearchParams({ returnTo: location.pathname + location.search + location.hash })}`} replace />
  return <Outlet key={user.id} />
}

export function Shell() {
  const { t } = useI18n()
  const { user } = useAuth()
  const { choice, setChoice } = useTheme()
  const location = useLocation()
  const space = useSpace()
  const shellRef = useRef<HTMLDivElement>(null)
  const [sidebarPreference, setSidebarPreference] = useState<boolean | null>(() => {
    try {
      const saved = localStorage.getItem('wb.sidebar.collapsed')
      return saved === null ? null : saved === '1'
    } catch { return null }
  })
  const [artifactsExpanded, setArtifactsExpanded] = useState(false)
  const [phone, setPhone] = useState(() => window.innerWidth < 768)
  const { navRef, triggerRef: menuRef, open: navigationOpen, openDrawer, closeDrawer } = useNavigationDrawer(phone, 'wb-page-content')
  const [{ shellWidth, railWidth }, setSize] = useState({ shellWidth: window.innerWidth, railWidth: 0 })
  const rest = location.pathname.slice(space.href().length)
  const section = sectionFor(rest)
  const visibleGroups = navGroups.map((group) => ({
    ...group, items: group.items.filter((item) => inSpace(item, space.personal)),
  })).filter(({ items }) => items.length > 0)
  const activeNav = section === 'history' ? 'chat' : section
  const folded = !phone && (sidebarPreference ?? shellWidth < 1180)

  useEffect(() => {
    if (sidebarPreference === null) return
    try { localStorage.setItem('wb.sidebar.collapsed', sidebarPreference ? '1' : '0') } catch { /* Keep the session preference. */ }
  }, [sidebarPreference])
  useLayoutEffect(() => user?.id ? installPageTracking(user.id) : undefined, [user?.id])
  useLayoutEffect(() => {
    pageChanged(workspaceURLWithUUIDs(location.pathname), location.search)
  }, [user?.id, location.pathname, location.search])
  useEffect(() => {
    const measure = () => {
      const narrow = window.innerWidth < 768
      setPhone(narrow)
      const next = { shellWidth: shellRef.current?.clientWidth || window.innerWidth, railWidth: narrow ? 0 : navRef.current?.offsetWidth ?? 0 }
      setSize((current) => current.shellWidth === next.shellWidth && current.railWidth === next.railWidth ? current : next)
      document.documentElement.style.setProperty('--wb-viewport-height', `${window.visualViewport?.height ?? window.innerHeight}px`)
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
  }, [navRef])
  useEffect(() => {
    setArtifactsExpanded(false)
  }, [location.pathname])

  const value = useMemo<ShellValue>(() => ({
    sidebarCollapsed: folded, phone, railHidden: phone, drawerOpen: navigationOpen,
    toggleSidebar: () => setSidebarPreference(!folded),
    showRail: () => phone ? openDrawer() : setSidebarPreference(false),
    openDrawer: () => phone ? openDrawer() : setSidebarPreference(false), closeDrawer,
    shellRef, navRef, shellWidth, railWidth,
    artifactsExpanded: section === 'chat' && artifactsExpanded, setArtifactsExpanded,
  }), [folded, phone, navigationOpen, openDrawer, closeDrawer, navRef, shellWidth, railWidth, section, artifactsExpanded])

  return <ShellContext.Provider value={value}>
    <div className="wb-app-frame" data-folded={folded || undefined}>
      <a className="wb-skip-link" href="#wb-page-content" hidden={navigationOpen}>{t('workbench.skipToContent')}</a>
      <header className="wb-global-head" inert={navigationOpen}>
        <div className="wb-global-head-inner">
          <div className="wb-header-brand">
            {phone ? <button ref={menuRef} type="button" className="wb-pane-switch" aria-label={t('workbench.layout.navigation')} title={t('workbench.layout.navigation')} aria-expanded={navigationOpen} aria-controls="wb-navigation"
              onClick={openDrawer}><MenuIcon size={18} /></button> : null}
            <Link className="wb-brand" aria-label="Facetivo" to={spaceHref(rememberedSpace(user?.id))}>
              <WorkbenchBrand />
            </Link>
          </div>
          <div className="wb-header-space"><SpaceSwitcher keep={spaceSectionPath(section, space.personal)} /></div>
          <div className="wb-global-account">
            <ConversationSearch key={location.key} />
            {!space.personal ? <Link className="wb-people-link" to={space.href('/members')} aria-label={t('spaces.people')}
              title={t('spaces.people')} aria-current={section === 'members' ? 'page' : undefined}><UsersIcon size={18} /></Link> : null}
            {!phone && <AppearanceControls theme={choice} toggleTheme={() => setChoice(choice === 'light' ? 'dark' : 'light')} />}
            <UserGuideLink href={space.href('/help')} title={t('guide.workbench')} />
            <AccountMenu />
          </div>
        </div>
      </header>
      <div className={`wb-shell${section === 'chat' && artifactsExpanded ? ' wb-artifacts-expanded' : ''}`} ref={shellRef}>
        <IconHints>
          <aside id="wb-navigation" data-nav-collapsed={folded || undefined}
            className={phone ? 'wb-mobile-navigation' : `wb-rail${folded ? ' wb-rail-collapsed' : ''}`}
            ref={navRef} aria-label={t('workbench.layout.navigation')} role={phone ? 'dialog' : undefined}
            aria-modal={navigationOpen || undefined} hidden={phone && !navigationOpen} inert={phone && !navigationOpen}>
            {phone && <div className="wb-mobile-navigation-head">
              <BrandMark size={30} />
              <div className="brand-text">
                <span className="brand-name">Facetivo</span>
                <span className="brand-sub">{space.group?.name ?? t('spaces.personal')}</span>
              </div>
              <button type="button" className="wb-pane-switch" aria-label={t('common.close')} onClick={closeDrawer}><CloseIcon size={18} /></button>
            </div>}
            <nav id="wb-navigation-links" className="nav wb-rail-links" aria-label={t('nav.primary')}>
              {visibleGroups.map(({ label, items, footer }) =>
                <NavigationGroup key={items[0].section} label={label ? t(label) : undefined} footer={footer}>
                  {items.map((item) =>
                    <Link key={item.path} to={space.href(item.path)} className="nav-item wb-rail-item"
                      aria-current={activeNav === item.section ? 'page' : undefined}
                      aria-label={t(item.label)} data-icon-hint={folded ? t(item.label) : undefined}>
                      <span className="nav-icon">{item.icon}</span>
                      {!folded && <span className="nav-label">{t(item.label)}</span>}
                    </Link>)}
                </NavigationGroup>)}
            </nav>
            {!phone && <button type="button" className="nav-item sidebar-collapse wb-rail-toggle" aria-controls="wb-navigation-links"
              aria-label={t(folded ? 'layout.expandSidebar' : 'layout.collapseSidebar')} data-icon-hint={folded ? t('layout.expandSidebar') : undefined}
              aria-expanded={!folded} onClick={value.toggleSidebar}>
              <span className="nav-icon"><PanelLeftIcon size={18} /></span>
              {!folded && <span className="nav-label">{t('layout.collapseSidebar')}</span>}
            </button>}
          </aside>
        </IconHints>
        <div className="wb-page-host" id="wb-page-content" tabIndex={-1} inert={navigationOpen}><Outlet /></div>
      </div>
    </div>
  </ShellContext.Provider>
}
