import { useEffect, useState } from 'react'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { workbenchApi as api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { Button, Spinner } from '@console/components/ui'
import { KeyIcon, PlusIcon } from '@console/components/icons'
import PresetsPanel from '../../components/presets/PresetsPanel'
import PresetEditor from '../../components/presets/PresetEditor'
import '../configuration.css'
import { nextPage, useLoaded } from '../../paging'
import { useSpace } from '../../state/space'
import { useHeadSlot, usePaneOpen, useUnsavedNavigation, UnsavedDialog, WorkPane } from '../shell/Pane'

const PAGE_SIZE = 20

// Presets: what a conversation can install into its own context. The list is the page's own, opened
// from its title row, and a preset has an address, so the back button means what it looks like.
export function PresetsPage() {
  const { t } = useI18n()
  const { key: routedKey } = useParams()
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const space = useSpace()
  const creating = searchParams.get('create') === '1'
  const [dirty, setDirty] = useState(false)
  const navigation = useUnsavedNavigation(dirty)
  const listHref = space.href('/presets')
  const [open, setOpen] = usePaneOpen('presets')
  const head = useHeadSlot()

  // A preset is written into one space, and the address already says which. The list is that
  // space's presets — the same rule the agents page follows — and the term typed into its search
  // box is part of the question, so the answer is not just the rows that happen to have arrived.
  const homeKey = space.personal ? '' : space.key
  const [search, setSearch] = useState('')
  const [query, setQuery] = useState('')
  useEffect(() => {
    const timer = window.setTimeout(() => setQuery(search.trim()), 240)
    return () => window.clearTimeout(timer)
  }, [search])

  const presetsQuery = useInfiniteQuery({
    queryKey: ['presets', homeKey, query],
    queryFn: ({ pageParam }) =>
      api.listPresets({ home: homeKey, q: query, page: pageParam, pageSize: PAGE_SIZE }),
    initialPageParam: 1,
    getNextPageParam: nextPage,
  })
  const items = useLoaded(presetsQuery.data)
  const total = presetsQuery.data?.pages.at(-1)?.total ?? 0
  const detail = useQuery({
    queryKey: ['preset', homeKey, routedKey],
    queryFn: () => api.namedPreset(routedKey!, homeKey),
    enabled: Boolean(routedKey),
  })
  const editing = detail.data?.preset ?? null

  const showList = () => navigate(listHref)
  const openNewPreset = () => {
    if (creating) return
    navigate(`${listHref}?create=1`)
  }

  return (
    <>
      <WorkPane
        className="configuration-page"
        label={t('presets.title')}
        listHref={listHref}
        detailSelected={Boolean(routedKey || creating)}
        onShowList={showList}
        open={open}
        onOpenChange={setOpen}
        headSlot={head}
        head={creating || editing ? null : <h1 className="wb-page-title">{t('presets.title')}</h1>}
        panel={
          <><PresetsPanel
            items={items}
            total={total}
            loading={presetsQuery.isPending}
            fetching={presetsQuery.isFetchingNextPage}
            hasMore={Boolean(presetsQuery.hasNextPage)}
            onLoadMore={() => void presetsQuery.fetchNextPage()}
            search={search}
            onSearch={setSearch}
            searching={query !== ''}
            activeKey={routedKey ?? null}
            onSelect={(one) => {
              navigate(space.href(`/presets/${encodeURIComponent(one.key)}`), { replace: !creating && one.key === routedKey })
            }}
            onNew={openNewPreset}
          />
          {presetsQuery.isError ? <div className="wb-pane-empty" role="alert"><p>{t('common.loadFailed')}</p><Button onClick={() => void presetsQuery.refetch()}>{t('common.retry')}</Button></div> : null}
          </>
        }
      >
        {creating || editing ? (
          <PresetEditor
            key={creating ? 'new' : (editing?.id ?? 'new')}
            preset={creating ? null : editing}
            home={homeKey}
            headSlot={head.node}
            onDirtyChange={setDirty}
            onSaved={(saved) => {
              navigation.afterSave(space.href(`/presets/${encodeURIComponent(saved.key)}`))
            }}
            onDeleted={() => navigation.afterSave(listHref)}
          />
        ) : routedKey ? (
          <div className="wb-blank" role={detail.isError ? 'alert' : 'status'}>
            {detail.isPending ? <Spinner /> : <><p>{t('common.loadFailed')}</p><Button onClick={() => void detail.refetch()}>{t('common.retry')}</Button><Button onClick={showList}>{t('presets.title')}</Button></>}
          </div>
        ) : (
          <section className="configuration-overview" aria-labelledby="presets-overview-title">
            <header className="configuration-overview-head">
              <KeyIcon size={22} />
              <div><h2 id="presets-overview-title">{t('presets.landingTitle')}</h2>
                <p>{t('presets.landingText')}</p></div>
              <Button variant="primary" size="sm" icon={<PlusIcon size={14} />} onClick={openNewPreset}>{t('presets.new')}</Button>
            </header>
            <div className="configuration-overview-meta"><span>{t('presets.title')}</span><span>{total}</span></div>
            {presetsQuery.isPending ? <Spinner /> : items.length ? (
              <div className="configuration-overview-rows">
                {items.slice(0, 6).map((preset) => <button type="button" key={preset.id}
                  className="configuration-overview-row" onClick={() => navigate(space.href(`/presets/${encodeURIComponent(preset.key)}`))}>
                  <KeyIcon size={15} />
                  <span className="configuration-row-name">{preset.title}</span>
                  <span className="configuration-row-meta">/{preset.key}</span>
                  <span className="configuration-inline-meta">{t(`presets.kind.${preset.kind}`)}</span>
                </button>)}
              </div>
            ) : !presetsQuery.isError ? <p className="configuration-overview-empty">{query ? t('presets.emptyFiltered') : t('presets.emptyTitle')}</p> : null}
          </section>
        )}
      </WorkPane>
      <UnsavedDialog navigation={navigation} />
    </>
  )
}
