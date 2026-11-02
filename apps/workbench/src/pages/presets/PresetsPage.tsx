import { useMemo, useState } from 'react'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { Button, Modal } from '@console/components/ui'
import { KeyIcon, PlusIcon } from '@console/components/icons'
import PresetsPanel from '../../components/presets/PresetsPanel'
import PresetEditor from '../../components/presets/PresetEditor'
import { useSpace } from '../../state/space'
import { useHeadSlot, usePaneOpen, useUnsavedNavigation, WorkPane } from '../shell/Pane'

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

  const presetsQuery = useQuery({
    queryKey: ['presets'],
    queryFn: () => api.listPresets(),
  })

  // A preset is written into one space, and the address already says which. The list is that
  // space's presets — the same rule the agents page follows.
  const homeKey = space.personal ? '' : space.key
  const items = useMemo(
    () => (presetsQuery.data?.items ?? []).filter((one) => (one.groupId ?? '') === homeKey),
    [presetsQuery.data, homeKey],
  )
  const editing = routedKey ? (items.find((one) => one.key === routedKey) ?? null) : null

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
            loading={presetsQuery.isPending}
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
