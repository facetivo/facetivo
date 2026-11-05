import { useEffect, useState } from 'react'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useInfiniteQuery } from '@tanstack/react-query'
import { api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { Button, Modal, Spinner } from '@console/components/ui'
import { KeyIcon, PlusIcon } from '@console/components/icons'
import PresetsPanel from '../../components/presets/PresetsPanel'
import PresetEditor from '../../components/presets/PresetEditor'
import { nextPage, useLoaded } from '../../paging'
import { useSpace } from '../../state/space'
import { useHeadSlot, usePaneOpen, useUnsavedNavigation, WorkPane } from '../shell/Pane'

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
  const editing = routedKey ? (items.find((one) => one.key === routedKey) ?? null) : null

  // A preset has an address, and the address can name one that sits on a page nobody has scrolled
  // to. The editor is written from the row, so the list keeps asking until it holds that one — and
  // only for that: reading a preset by name is not the same as scrolling to the end of the library.
  useEffect(() => {
    if (!routedKey || editing || !presetsQuery.hasNextPage || presetsQuery.isFetchingNextPage) return
    void presetsQuery.fetchNextPage()
  }, [routedKey, editing, presetsQuery])

  const showList = () => navigate(listHref)
  const openNewPreset = () => {
    if (creating) return
    navigate(`${listHref}?create=1`)
  }

  return (
    <>
      <WorkPane
        label={t('presets.title')}
        listHref={listHref}
        detailSelected={Boolean(routedKey || creating)}
        onShowList={showList}
        open={open}
        onOpenChange={setOpen}
        headSlot={head}
        head={creating || editing ? null : <h1 className="wb-page-title">{t('presets.title')}</h1>}
        panel={
          <PresetsPanel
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
              if (!creating && one.key === routedKey) return
              navigate(space.href(`/presets/${encodeURIComponent(one.key)}`))
            }}
            onNew={openNewPreset}
          />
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
        ) : routedKey && presetsQuery.hasNextPage ? (
          // The address names a preset the list has not reached yet. A blank editor here would be a
          // form that overwrites somebody's writing with an empty key the moment it is saved.
          <div className="wb-blank">
            <Spinner />
          </div>
        ) : (
          <div className="ag-empty-main">
            <span className="ag-empty-glyph">
              <KeyIcon size={26} />
            </span>
            <h1 className="ag-empty-title">{t('presets.landingTitle')}</h1>
            <p className="ag-empty-text">{t('presets.landingText')}</p>
            <Button variant="primary" icon={<PlusIcon size={14} />} onClick={openNewPreset}>
              {t('presets.new')}
            </Button>
          </div>
        )}
      </WorkPane>
      <Modal
        open={navigation.blocker.state === 'blocked'}
        onClose={navigation.cancel}
        title={t('agents.unsavedTitle')}
        size="sm"
        footer={
          <>
            <Button variant="secondary" onClick={navigation.cancel}>
              {t('agents.keepEditing')}
            </Button>
            <Button variant="danger" onClick={navigation.discard}>
              {t('agents.discard')}
            </Button>
          </>
        }
      >
        <p className="muted">{t('agents.unsaved')}</p>
      </Modal>
    </>
  )
}
