import { useState } from 'react'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { workbenchApi as api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { Button, Spinner } from '@console/components/ui'
import { KeyIcon, PlusIcon } from '@console/components/icons'
import { DiscardChangesDialog } from '../../components/DiscardChangesDialog'
import { ResourceDirectory, ResourceDirectoryLink } from '../../components/ResourceDirectory'
import LoadMore from '../../components/LoadMore'
import PresetEditor from '../../components/presets/PresetEditor'
import '../configuration.css'
import { useDirectoryQuery, nextPage, useLoaded } from '../../paging'
import { useSpace } from '../../state/space'
import { useHeadSlot, usePaneOpen, useUnsavedNavigation, WorkPane } from '../shell/Pane'

const PAGE_SIZE = 20

// Presets: what a conversation can install into its own context. The list is the page's own, opened
// from its title row, and a preset has an address, so the back button means what it looks like.
export function PresetsPage() {
  const { t, errorText } = useI18n()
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
  const query = useDirectoryQuery(search)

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
        directoryIndex
        className="configuration-page"
        label={t('presets.title')}
        listHref={listHref}
        detailSelected={Boolean(routedKey || creating)}
        onShowList={showList}
        open={open}
        onOpenChange={setOpen}
        headSlot={head}
        head={creating || editing ? null : <h1 className="wb-page-title">{t('presets.title')}</h1>}
        listAction={!creating ? <Button variant={routedKey ? 'secondary' : 'primary'} size="sm" iconLabel={t('presets.new')} icon={<PlusIcon size={16} />} onClick={openNewPreset} /> : null}
        panel={
          <ResourceDirectory label={t('presets.title')} columns={{ name: t('presets.name'), detail: t('presets.kind'), meta: t('presets.key') }}
            count={total} placeholder={t('presets.search')}
            search={search} onSearch={setSearch} pending={presetsQuery.isPending}
            error={presetsQuery.isError ? errorText(presetsQuery.error) : undefined} onRetry={() => void presetsQuery.refetch()}
            empty={!items.length ? t(query ? 'presets.emptyFiltered' : 'presets.emptyTitle') : undefined}>
            {items.map((preset) => <ResourceDirectoryLink key={preset.id}
              href={space.href(`/presets/${encodeURIComponent(preset.key)}`)} current={!creating && preset.key === routedKey}
              icon={<KeyIcon size={16} />} name={preset.title} detail={t(`presets.kind.${preset.kind}`)}
              meta={`/${preset.key}`} title={`${preset.title} · /${preset.key} · ${t(`presets.kind.${preset.kind}`)}`} />)}
            {presetsQuery.hasNextPage ? <LoadMore fetching={presetsQuery.isFetchingNextPage} onReach={() => void presetsQuery.fetchNextPage()} /> : null}
          </ResourceDirectory>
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
        ) : null}
      </WorkPane>
      <DiscardChangesDialog {...navigation.discardPrompt} />
    </>
  )
}
