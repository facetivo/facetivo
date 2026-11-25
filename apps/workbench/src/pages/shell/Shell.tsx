import { createContext, useContext, useEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode, RefObject } from 'react'
import { Link, Navigate, Outlet, useLocation, useNavigate } from 'react-router-dom'
import { useI18n } from '@console/i18n'
import { useAuth } from '@console/state/auth'
import {
  DashboardIcon, ChevronLeftIcon, ChevronRightIcon, KeyIcon, NotePenIcon,
  SchemaIcon, PlusIcon, RobotIcon, SettingsIcon, WorkbenchIcon, MenuIcon, UsersIcon, CloseIcon,
} from '@console/components/icons'
import { installPageTracking, pageChanged } from '@console/lib/analytics'
import { rememberedSpace, spaceHref, useSpace } from '../../state/space'
import type { MessageKey } from '@console/i18n/locales/en'
import { AccountMenu } from './AccountMenu'
import { SpaceSwitcher } from './SpaceSwitcher'
import './shell.css'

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
type Section = 'chat' | 'docs' | 'dashboards' | 'presets' | 'datasets' | 'agents' | 'settings' | 'members' | 'connectors'

const sections: Array<{ path: string; section: Section; label: MessageKey; icon: ReactNode }> = [
  { path: '', section: 'chat', label: 'nav.workbench', icon: <WorkbenchIcon size={18} /> },
  { path: '/doc', section: 'docs', label: 'docs.title', icon: <NotePenIcon size={18} /> },
  { path: '/dashboard', section: 'dashboards', label: 'dashboards.title', icon: <DashboardIcon size={18} /> },
  { path: '/datasets', section: 'datasets', label: 'nav.datasets', icon: <SchemaIcon size={18} /> },
  { path: '/agents', section: 'agents', label: 'agents.title', icon: <RobotIcon size={18} /> },
  { path: '/presets', section: 'presets', label: 'presets.title', icon: <KeyIcon size={18} /> },
  { path: '/settings', section: 'settings', label: 'spaces.settings', icon: <SettingsIcon size={18} /> },
]

export function sectionFor(path: string): Section {
  const normalized = path.replace(/\/+$/, '')
  if (normalized === '/members') return 'members'
  if (normalized.startsWith('/connectors')) return 'connectors'
  return sections.find((one) => one.path && (normalized === one.path || normalized.startsWith(one.path + '/')))?.section ?? 'chat'
}

export function spaceSectionPath(section: Section, personal: boolean): string {
  if (section === 'members') return personal ? '' : '/members'
  if (section === 'connectors') return personal ? '/connectors' : ''
  if (section === 'settings' && personal) return ''
  return sections.find((one) => one.section === section)?.path ?? ''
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
  if (!ready) return <div className="boot" />
  if (!user) return <Navigate to={`/login?${new URLSearchParams({ returnTo: location.pathname + location.search + location.hash })}`} replace />
  return <Outlet key={user.id} />
}

export function Shell() {
  const { t } = useI18n()
  const { user } = useAuth()
  const navigate = useNavigate()
  const location = useLocation()
  const space = useSpace()
  const shellRef = useRef<HTMLDivElement>(null)
  const navRef = useRef<HTMLElement>(null)
  const menuRef = useRef<HTMLButtonElement>(null)
  const pageRef = useRef<HTMLDivElement>(null)
  const [sidebarCollapsed, setSidebarCollapsed] = useState(() => window.innerWidth < 1180 && window.innerWidth >= 768)
  const [artifactsExpanded, setArtifactsExpanded] = useState(false)
  const [phone, setPhone] = useState(() => window.innerWidth < 768)
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [{ shellWidth, railWidth }, setSize] = useState({ shellWidth: window.innerWidth, railWidth: 0 })
  const rest = location.pathname.slice(space.href().length)
  const section = sectionFor(rest)
  const folded = phone ? false : sidebarCollapsed
  const visibleSections = sections.filter((one) => one.section !== 'settings' || !space.personal)

  useEffect(() => installPageTracking(), [])
  useEffect(() => { pageChanged(location.pathname) }, [location.pathname])
  useEffect(() => {
    const measure = () => {
      const narrow = window.innerWidth < 768
      setPhone(narrow)
      const next = { shellWidth: shellRef.current?.clientWidth ?? window.innerWidth, railWidth: narrow ? 0 : navRef.current?.offsetWidth ?? 0 }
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
    setDrawerOpen(false)
    setArtifactsExpanded(false)
  }, [location.pathname])
  useEffect(() => {
    if (!drawerOpen || !phone) return
    const trigger = menuRef.current
    const first = navRef.current?.querySelector<HTMLElement>('button, a[href]')
    first?.focus()
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && !event.defaultPrevented) { event.preventDefault(); setDrawerOpen(false) }
      if (event.key !== 'Tab') return
      const nodes = [...navRef.current?.querySelectorAll<HTMLElement>('button:not(:disabled), a[href]') ?? []]
      const start = nodes[0], end = nodes.at(-1)
      if (event.shiftKey && document.activeElement === start) { event.preventDefault(); end?.focus() }
      else if (!event.shiftKey && document.activeElement === end) { event.preventDefault(); start?.focus() }
    }
    document.addEventListener('keydown', onKey)
    return () => { document.removeEventListener('keydown', onKey); trigger?.focus() }
  }, [drawerOpen, phone])

  const value = useMemo<ShellValue>(() => ({
    sidebarCollapsed: folded, phone, railHidden: phone, drawerOpen,
    toggleSidebar: () => setSidebarCollapsed((current) => !current),
    showRail: () => setSidebarCollapsed(false), openDrawer: () => setDrawerOpen(true), closeDrawer: () => setDrawerOpen(false),
    shellRef, navRef, shellWidth, railWidth,
    artifactsExpanded: section === 'chat' && artifactsExpanded, setArtifactsExpanded,
  }), [folded, phone, drawerOpen, shellWidth, railWidth, section, artifactsExpanded])

  return <ShellContext.Provider value={value}>
    <div className="wb-app-frame">
      <header className="wb-global-head">
        {phone ? <button ref={menuRef} className="wb-pane-switch" type="button" aria-label={t('nav.openSidebar')}
          aria-expanded={drawerOpen} aria-controls="wb-navigation" onClick={() => setDrawerOpen(!drawerOpen)}><MenuIcon size={18} /></button> : null}
        <Link className="wb-brand" to={spaceHref(rememberedSpace(user?.id))}>facetivo</Link>
        <nav className="wb-global-links" aria-label={t('nav.primary')}>
          <Link to={spaceHref(rememberedSpace(user?.id))} aria-current="page">{t('nav.workbench')}</Link>
        </nav>
        <div className="wb-global-account">
          {!space.personal ? <Link className="wb-people-link" to={space.href('/members')} aria-label={t('spaces.people')}
            title={space.group?.name} aria-current={section === 'members' ? 'page' : undefined}><UsersIcon size={17} /><span>{t('spaces.people')}</span></Link> : null}
          <AccountMenu flat />
        </div>
      </header>
      <div className={`wb-shell${section === 'chat' && artifactsExpanded ? ' wb-artifacts-expanded' : ''}`} ref={shellRef}>
        {phone && drawerOpen ? <div className="wb-rail-scrim" role="presentation" onClick={() => setDrawerOpen(false)} /> : null}
        <aside id="wb-navigation" className={`wb-rail${folded ? ' wb-rail-collapsed' : ''}${phone ? ' wb-rail-drawer' : ''}${phone && drawerOpen ? ' wb-rail-drawer-open' : ''}`}
          ref={navRef} inert={phone && !drawerOpen} aria-label={t('nav.resources')}>
          <div className="wb-rail-head">
            <SpaceSwitcher keep={spaceSectionPath(section, space.personal)} collapsed={folded} />
            {phone ? <button className="wb-pane-switch" type="button" aria-label={t('common.close')} onClick={() => setDrawerOpen(false)}><CloseIcon size={16} /></button> : null}
          </div>
          <div className="wb-rail-divider" />
          <button type="button" className="wb-rail-item" aria-label={t('workbench.new')}
            title={folded ? t('workbench.new') : undefined} onClick={() => { setDrawerOpen(false); navigate(space.href()) }}>
            <PlusIcon size={18} />{folded ? null : <span className="wb-rail-label">{t('workbench.new')}</span>}
          </button><div className="wb-rail-divider" />
          <nav className="wb-rail-links">{visibleSections.map((item) => <Link key={item.path} to={space.href(item.path)}
            className={`wb-rail-item${section === item.section ? ' wb-rail-item-on' : ''}`} aria-current={section === item.section ? 'page' : undefined}
            title={folded ? t(item.label) : undefined} onClick={() => setDrawerOpen(false)}>
            {item.icon}{folded ? null : <span className="wb-rail-label">{t(item.label)}</span>}
          </Link>)}</nav>
          {!phone ? <div className="wb-rail-bottom"><button type="button" className="wb-rail-btn wb-rail-toggle"
            aria-label={t(folded ? 'nav.expandSidebar' : 'nav.collapseSidebar')} aria-expanded={!folded} onClick={value.toggleSidebar}>
            {folded ? <ChevronRightIcon size={18} /> : <ChevronLeftIcon size={18} />}
          </button></div> : null}
        </aside>
        <div className="wb-page-host" ref={pageRef} inert={phone && drawerOpen}><Outlet /></div>
      </div>
    </div>
  </ShellContext.Provider>
}
