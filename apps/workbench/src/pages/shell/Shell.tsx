import { createContext, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode, RefObject } from 'react'
import { Link, Navigate, Outlet, useLocation } from 'react-router-dom'
import { useI18n } from '@console/i18n'
import { useAuth } from '@console/state/auth'
import { SessionLoading } from '@console/components/ui'
import { UserGuideLink } from '@console/components/UserGuideLink'
import {
  BookOpenIcon, ConnectorIcon, DashboardIcon, NotePenIcon, PanelLeftIcon,
  SchemaIcon, RobotIcon, SettingsIcon, WorkbenchIcon, UsersIcon, MenuIcon, CloseIcon,
  ToolIcon,
} from '@console/components/icons'
import { installPageTracking, pageChanged } from '@console/lib/analytics'
import { rememberedSpace, spaceHref, useSpace } from '../../state/space'
import { workspaceURLWithUUIDs } from '../../routing/workspaceUrl'
import type { MessageKey } from '@console/i18n/locales/en'
import { AccountMenu } from './AccountMenu'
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

const navGroups: { label?: MessageKey; items: NavItem[] }[] = [
  { items: [
    { path: '', section: 'chat', label: 'nav.conversations', icon: <WorkbenchIcon size={17} /> },
  ] },
  { label: 'nav.resources', items: [
    { path: '/datasets', section: 'datasets', label: 'nav.datasets', icon: <SchemaIcon size={17} /> },
    { path: '/handbook', section: 'handbook', label: 'handbook.title', icon: <BookOpenIcon size={17} /> },
    { path: '/external-tools', section: 'external-tools', label: 'externalTools.title', icon: <ToolIcon size={17} /> },
  ] },
  { label: 'nav.artifacts', items: [
    { path: '/dashboard', section: 'dashboards', label: 'dashboards.title', icon: <DashboardIcon size={17} /> },
    { path: '/doc', section: 'docs', label: 'docs.title', icon: <NotePenIcon size={17} /> },
  ] },
  { label: 'workbench.tools', items: [
    { path: '/agents', section: 'agents', label: 'agents.title', icon: <RobotIcon size={17} /> },
    { path: '/integrations', section: 'integrations', label: 'integrations.title', icon: <ConnectorIcon size={17} /> },
    { path: '/settings', section: 'settings', label: 'spaces.settings', icon: <SettingsIcon size={17} />, scope: 'group' },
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
  const location = useLocation()
  const space = useSpace()
  const shellRef = useRef<HTMLDivElement>(null)
  const navRef = useRef<HTMLElement>(null)
  const menuRef = useRef<HTMLButtonElement>(null)
  const [navigationOpen, setNavigationOpen] = useState(false)
  const [sidebarPreference, setSidebarPreference] = useState<boolean | null>(() => {
    try {
      const saved = localStorage.getItem('wb.sidebar.collapsed')
      return saved === null ? null : saved === '1'
    } catch { return null }
  })
  const [artifactsExpanded, setArtifactsExpanded] = useState(false)
  const [phone, setPhone] = useState(() => window.innerWidth < 768)
  const [{ shellWidth, railWidth }, setSize] = useState({ shellWidth: window.innerWidth, railWidth: 0 })
  const rest = location.pathname.slice(space.href().length)
  const section = sectionFor(rest)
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
  }, [])
  useEffect(() => {
    setArtifactsExpanded(false)
    setNavigationOpen(false)
  }, [location.pathname])
  useEffect(() => {
    if (!phone) setNavigationOpen(false)
  }, [phone])
  useEffect(() => {
    if (!phone || !navigationOpen) return
    const nav = navRef.current
    const trigger = menuRef.current
    nav?.querySelector<HTMLElement>('button:not(:disabled), a[href]')?.focus()
    const onKey = (event: KeyboardEvent) => {
      if (event.defaultPrevented) return
      const target = document.activeElement
      if (!(target instanceof HTMLElement) || !nav?.contains(target)) return
      if (event.key === 'Escape') { event.preventDefault(); setNavigationOpen(false) }
      if (event.key !== 'Tab') return
      const nodes = [...nav.querySelectorAll<HTMLElement>('button:not(:disabled), a[href]')]
      const first = nodes[0], last = nodes.at(-1)
      if (event.shiftKey && target === first) { event.preventDefault(); last?.focus() }
      else if (!event.shiftKey && target === last) { event.preventDefault(); first?.focus() }
    }
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('keydown', onKey)
      trigger?.focus()
    }
  }, [phone, navigationOpen])

  const value = useMemo<ShellValue>(() => ({
    sidebarCollapsed: folded, phone, railHidden: phone, drawerOpen: phone && navigationOpen,
    toggleSidebar: () => setSidebarPreference(!folded),
    showRail: () => phone ? setNavigationOpen(true) : setSidebarPreference(false),
    openDrawer: () => phone ? setNavigationOpen(true) : setSidebarPreference(false), closeDrawer: () => setNavigationOpen(false),
    shellRef, navRef, shellWidth, railWidth,
    artifactsExpanded: section === 'chat' && artifactsExpanded, setArtifactsExpanded,
  }), [folded, phone, navigationOpen, shellWidth, railWidth, section, artifactsExpanded])

  return <ShellContext.Provider value={value}>
    <div className="wb-app-frame">
      <a className="wb-skip-link" href="#wb-page-content" hidden={phone && navigationOpen}>{t('workbench.skipToContent')}</a>
      <header className="wb-global-head" inert={phone && navigationOpen}>
        <div className="wb-global-head-inner">
          <div className="wb-header-brand">
            {phone ? <button ref={menuRef} type="button" className="wb-pane-switch" aria-label={t('workbench.layout.navigation')} title={t('workbench.layout.navigation')} aria-expanded={navigationOpen} aria-controls="wb-navigation"
              onClick={() => setNavigationOpen(!navigationOpen)}><MenuIcon size={18} /></button> : null}
            <Link className="wb-brand" aria-label="Facetivo" to={spaceHref(rememberedSpace(user?.id))}>
              <WorkbenchBrand />
            </Link>
          </div>
          <div className="wb-header-space"><SpaceSwitcher keep={spaceSectionPath(section, space.personal)} /></div>
          <div className="wb-global-account">
            {!space.personal ? <Link className="wb-people-link" to={space.href('/members')} aria-label={t('spaces.people')}
              title={t('spaces.people')} aria-current={section === 'members' ? 'page' : undefined}><UsersIcon size={17} /></Link> : null}
            <UserGuideLink href={space.href('/help')} title={t('guide.workbench')} />
            <AccountMenu />
          </div>
        </div>
      </header>
      <div className={`wb-shell${section === 'chat' && artifactsExpanded ? ' wb-artifacts-expanded' : ''}`} ref={shellRef}>
        <aside id="wb-navigation" className={phone ? 'wb-mobile-navigation' : `wb-rail${folded ? ' wb-rail-collapsed' : ''}`}
          ref={navRef} aria-label={t('workbench.layout.navigation')} role={phone ? 'dialog' : undefined} aria-modal={phone && navigationOpen ? true : undefined}
          hidden={phone && !navigationOpen} inert={phone && !navigationOpen}>
          {phone ? <div className="wb-mobile-navigation-head"><span>{t('workbench.layout.navigation')}</span><button type="button" className="wb-pane-switch" aria-label={t('common.close')} onClick={() => setNavigationOpen(false)}><CloseIcon size={18} /></button></div> : null}
          <nav className="wb-rail-links" aria-label={t('nav.primary')}>
            {navGroups.map(({ label, items }) => <div className="wb-nav-group" key={label ?? 'conversation'}
              role={label ? 'group' : undefined} aria-label={label ? t(label) : undefined}>
              {label && !folded ? <div className="wb-nav-label" aria-hidden="true">{t(label)}</div> : null}
              {items.filter((item) => inSpace(item, space.personal)).map((item) =>
                <Link key={item.path} to={space.href(item.path)} className="wb-rail-item"
                  aria-current={activeNav === item.section ? 'page' : undefined}
                  aria-label={t(item.label)} title={folded ? t(item.label) : undefined} onClick={() => setNavigationOpen(false)}>
                  {item.icon}{folded ? null : <span className="wb-rail-label">{t(item.label)}</span>}
                </Link>)}
            </div>)}
          </nav>
          {!phone ? <button type="button" className="wb-rail-item wb-rail-toggle"
            aria-label={t(folded ? 'nav.expandSidebar' : 'nav.collapseSidebar')} title={t(folded ? 'nav.expandSidebar' : 'nav.collapseSidebar')}
            aria-expanded={!folded} onClick={value.toggleSidebar}>
            <PanelLeftIcon size={17} />
          </button> : null}
        </aside>
        <div className="wb-page-host" id="wb-page-content" tabIndex={-1} inert={phone && navigationOpen}><Outlet /></div>
      </div>
    </div>
  </ShellContext.Provider>
}
