import { useId, useRef, useState } from 'react'
import { Navigate, useLocation, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { workbenchApi as api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { useI18n } from '@console/i18n'
import { Button, Spinner, Tabs } from '@console/components/ui'
import { AccessIcon, NotePenIcon, PencilIcon, PlayIcon, PlusIcon, UploadIcon } from '@console/components/icons'
import { DiscardChangesDialog } from '../../components/DiscardChangesDialog'
import { DirectoryResults, DirectorySectionContent, DirectoryToolbar, ResourceDirectoryLink, useDirectorySearch } from '../../components/ResourceDirectory'
import LoadMore from '../../components/LoadMore'
import PresetEditor from '../../components/presets/PresetEditor'
import { nextPage, useDirectoryQuery, useLoaded } from '../../paging'
import { workspaceRouteID } from '../../routing/workspaceUrl'
import { useSpace } from '../../state/space'
import { useHeadSlot, usePaneOpen, useUnsavedNavigation, WorkPane } from '../shell/Pane'
import { BriefEditor } from './BriefEditor'
import { BriefImport } from './BriefImport'
import { HandbookReader } from './HandbookReader'
import '../configuration.css'
import './handbook.css'

const PAGE_SIZE = 30
const tabs = {
  briefs: { label: 'handbook.briefs', create: 'handbook.newBrief', empty: 'handbook.emptyBriefs', icon: NotePenIcon },
  playbooks: { label: 'handbook.playbooks', create: 'handbook.newPlaybook', empty: 'handbook.emptyPlaybooks', icon: PlayIcon },
  guidelines: { label: 'handbook.guidelines', create: 'handbook.newGuideline', empty: 'handbook.emptyGuidelines', icon: AccessIcon },
} as const
type Tab = keyof typeof tabs

function handbookPath(tab: Tab, query = '', id?: string, form?: 'create' | 'edit') {
  const params = new URLSearchParams({ tab })
  if (query) params.set('q', query)
  if (form) params.set(form, '1')
  return `/handbook${id ? `/${encodeURIComponent(id)}` : ''}?${params}`
}

function changesEditor(current: { pathname: string; search: string }, next: { pathname: string; search: string }) {
  const editorSearch = (search: string) => {
    const params = new URLSearchParams(search)
    return ['tab', 'create', 'edit'].map((key) => params.get(key)).join(':')
  }
  return current.pathname !== next.pathname || editorSearch(current.search) !== editorSearch(next.search)
}

export function HandbookPage() {
  const space = useSpace()
  return <HandbookWorkspace key={space.key} space={space} />
}

function HandbookWorkspace({ space }: { space: ReturnType<typeof useSpace> }) {
  const { t, errorText } = useI18n()
  const { user } = useAuth()
  const { state } = useLocation()
  const navigate = useNavigate()
  const id = workspaceRouteID(useParams().id)
  const [params, setParams] = useSearchParams()
  const requested = params.get('tab')
  const tab: Tab = requested === 'playbooks' || requested === 'guidelines' ? requested : 'briefs'
  const category = tabs[tab]
  const kind = tab === 'playbooks' ? 'playbook' : 'guideline'
  const home = space.homeKey
  const canEdit = tab === 'briefs' ? space.canEdit : true
  const creating = !id && canEdit && params.get('create') === '1'
  const editing = Boolean(id) && canEdit && params.get('edit') === '1'
  const search = params.get('q') || ''
  const query = useDirectoryQuery(search, tab)
  const listHref = space.href(handbookPath(tab, search))
  const detailHref = id ? space.href(handbookPath(tab, search, id)) : listHref

  const [dirty, setDirty] = useState(false)
  const [open, setOpen] = usePaneOpen('handbook', true)
  const [importing, setImporting] = useState(false)
  const [newBrief, setNewBrief] = useState({ sequence: 0, published: true })
  const searchOf = useRef<Partial<Record<Tab, string>>>({})
  const head = useHeadSlot()
  const tabId = useId()
  const navigation = useUnsavedNavigation(dirty, changesEditor)

  const briefs = useInfiniteQuery({
    queryKey: ['briefs', home, 'handbook', query], enabled: tab === 'briefs',
    queryFn: ({ pageParam }) => api.listBriefs({ home, q: query, page: pageParam, pageSize: PAGE_SIZE }),
    initialPageParam: 1, getNextPageParam: nextPage,
  })
  const presets = useInfiniteQuery({
    queryKey: ['presets', home, kind, query], enabled: tab !== 'briefs',
    queryFn: ({ pageParam }) => api.listPresets({ home, kind, q: query, page: pageParam, pageSize: PAGE_SIZE }),
    initialPageParam: 1, getNextPageParam: nextPage,
  })
  const briefDetail = useQuery({
    queryKey: ['brief', home, id], enabled: tab === 'briefs' && Boolean(id), queryFn: () => api.brief(id!),
  })
  const presetDetail = useQuery({
    queryKey: ['handbook-preset', home, id], enabled: tab !== 'briefs' && Boolean(id), queryFn: () => api.getPreset(id!),
  })
  const brief = briefDetail.data?.brief
  const preset = presetDetail.data?.preset
  const detail = tab === 'briefs' ? briefDetail : presetDetail
  const candidate = tab === 'briefs' ? brief : preset?.kind === kind ? preset : undefined
  const item = candidate && (candidate.groupId || '') === home ? candidate : undefined
  const listing = tab === 'briefs' ? briefs : presets
  const briefItems = useLoaded(briefs.data)
  const presetItems = useLoaded(presets.data)
  const empty = !(tab === 'briefs' ? briefItems.length : presetItems.length)
  const RowIcon = category.icon
  const showList = () => navigate(listHref)
  const openCreate = () => {
    setNewBrief({ sequence: 0, published: true })
    navigate(space.href(handbookPath(tab, search, undefined, 'create')))
  }
  const showReader = () => navigate(detailHref)

  const changeSearch = (value: string) => {
    setParams((previous) => {
      const next = new URLSearchParams(previous)
      if (value) next.set('q', value)
      else next.delete('q')
      return next
    }, { replace: true, preventScrollReset: true, state })
  }

  const { field, clearSearch } = useDirectorySearch(search, changeSearch)
  const changeTab = (next: Tab) => {
    searchOf.current[tab] = search
    navigate(space.href(handbookPath(next, searchOf.current[next])))
  }

  const saved = (entry: { id: string }) => navigation.afterSave(space.href(handbookPath(tab, search, entry.id)), { replace: true })
  const deleted = () => navigation.afterSave(listHref, { replace: true })
  const hasEditor = creating || editing && Boolean(item)
  const showTitle = !hasEditor && !item
  const rowHref = (entryId: string) => space.href(handbookPath(tab, search, entryId))

  return <>
    <WorkPane directoryIndex className="configuration-page handbook-page" label={t('handbook.title')} listHref={space.href(handbookPath(tab))}
      detailSelected={Boolean(id || creating)} open={open} onOpenChange={setOpen} headSlot={head}
      onShowList={showList}
      detailBack={id && !editing ? { label: t('workbench.layout.backToList', { name: t(category.label) }), onClick: showList } : undefined}
      head={showTitle ? <h1 className="wb-page-title">{t('handbook.title')}</h1> : !hasEditor && item ?
        <header className="configuration-resource-head">
          <h1 className="wb-resource-title" title={item.title}>{item.title}</h1>
          {canEdit ? <Button variant="ghost" size="sm" iconLabel={t('common.edit')} icon={<PencilIcon size={16} />}
            onClick={() => navigate(space.href(handbookPath(tab, search, id, 'edit')))} /> : null}
        </header> : null}
      panel={<div className="resource-directory resource-directory-tabbed">
        <DirectorySectionContent section={{
          panelID: `${tabId}-panel-${tab}`,
          tabID: `${tabId}-tab-${tab}`,
          navigation: <>
            <Tabs id={tabId} value={tab} label={t('handbook.sections')} onChange={changeTab} className="resource-directory-tabs"
              items={(Object.keys(tabs) as Tab[]).map((value) => ({ value, label: t(tabs[value].label) }))} />
            {(Object.keys(tabs) as Tab[]).filter((value) => value !== tab).map((value) => <div key={value} hidden
              id={`${tabId}-panel-${value}`} role="tabpanel" aria-labelledby={`${tabId}-tab-${value}`} />)}
          </>,
        }}>
          <DirectoryToolbar {...field} placeholder={t('handbook.search', { category: t(category.label) })}
            controls={canEdit ? <div className="handbook-directory-actions">
              {tab === 'briefs' ? <Button variant="secondary" size="sm" className="handbook-import-launch" aria-label={t('handbook.importCSV')}
                title={t('handbook.importCSV')} icon={<UploadIcon size={15} />} onClick={() => setImporting(true)}>
                <span>{t('handbook.importCSV')}</span>
              </Button> : null}
              {!creating ? <Button variant="primary" size="sm" iconLabel={t(category.create)} icon={<PlusIcon size={16} />} onClick={openCreate} /> : null}
            </div> : undefined} />
          <DirectoryResults onClearSearch={clearSearch}
            columns={tab === 'briefs' ? { name: t('presets.name'), detail: t('handbook.source'), meta: t('handbook.effectiveFrom') } : undefined}
            pending={listing.isPending || (empty && query !== search.trim())}
            error={listing.isError && !listing.isFetchNextPageError ? errorText(listing.error) : undefined}
            onRetry={() => void listing.refetch()} empty={empty ? t(query ? 'common.nothingMatches' : category.empty) : undefined}>
            {tab === 'briefs' ? briefItems.map((entry) => <ResourceDirectoryLink key={entry.id} href={rowHref(entry.id)} current={entry.id === id}
              icon={<RowIcon size={16} />} name={entry.title} tag={entry.published ? undefined : t('handbook.draft')}
              detail={entry.source || undefined} meta={entry.effectiveFrom ? <time dateTime={entry.effectiveFrom}>{entry.effectiveFrom}</time> : undefined} />)
              : presetItems.map((entry) => <ResourceDirectoryLink key={entry.id} href={rowHref(entry.id)} current={entry.id === id}
                icon={<RowIcon size={16} />} name={entry.title} />)}
            {listing.isFetchNextPageError ? <div className="wb-pane-empty" role="alert">
              {errorText(listing.error)}{' '}
              <Button size="sm" loading={listing.isFetchingNextPage} onClick={() => void listing.fetchNextPage()}>{t('common.retry')}</Button>
            </div> : listing.hasNextPage ? <LoadMore fetching={listing.isFetchingNextPage} onReach={() => void listing.fetchNextPage()} /> : null}
          </DirectoryResults>
        </DirectorySectionContent>
      </div>}>
      {hasEditor ? tab === 'briefs' ?
        <BriefEditor key={creating ? `new-${newBrief.sequence}` : id} brief={creating ? undefined : brief} home={home} headSlot={head.node}
          initialPublished={newBrief.published}
          onDirtyChange={setDirty} onSaved={saved} onDeleted={deleted} onCancel={showReader}
          onContinue={(published) => setNewBrief((current) => ({ sequence: current.sequence + 1, published }))} /> :
        <PresetEditor key={creating ? 'new' : id} preset={creating ? null : preset ?? null} kind={kind} home={home}
          headSlot={head.node} canDelete={Boolean(space.canManage || preset?.ownerId === user?.id)}
          onDirtyChange={setDirty} onSaved={saved} onDeleted={deleted} onCancel={showReader} /> :
        item ? <HandbookReader item={item} /> : id ?
          <div className="wb-blank" role={detail.isPending ? 'status' : 'alert'}>
            {detail.isPending ? <Spinner /> : <>
              <p>{detail.isError ? errorText(detail.error) : t('common.loadFailed')}</p>
              {detail.isError ? <Button onClick={() => void detail.refetch()}>{t('common.retry')}</Button> : null}
              <Button onClick={showList}>{t('handbook.title')}</Button>
            </>}
          </div> : null}
    </WorkPane>
    {importing ? <BriefImport home={home} onClose={() => setImporting(false)} /> : null}
    <DiscardChangesDialog {...navigation.discardPrompt} />
  </>
}

export function LegacyPresetRoute() {
  const { t, errorText } = useI18n()
  const { key } = useParams()
  const [params] = useSearchParams()
  const space = useSpace()
  const lookup = useQuery({
    queryKey: ['preset', space.homeKey, key], enabled: Boolean(key), queryFn: () => api.namedPreset(key!, space.homeKey),
  })
  const search = params.get('q') ?? ''
  if (!key) return <Navigate replace to={space.href(handbookPath('guidelines', search, undefined, params.get('create') === '1' ? 'create' : undefined))} />
  if (lookup.data) {
    const { preset } = lookup.data
    return <Navigate replace to={space.href(handbookPath(preset.kind === 'playbook' ? 'playbooks' : 'guidelines', search, preset.id))} />
  }
  return <main className="wb-main"><div className="wb-blank" role={lookup.isError ? 'alert' : 'status'}>
    {lookup.isPending ? <Spinner /> : <><p>{errorText(lookup.error)}</p>
      <Button onClick={() => void lookup.refetch()}>{t('common.retry')}</Button></>}
  </div></main>
}
