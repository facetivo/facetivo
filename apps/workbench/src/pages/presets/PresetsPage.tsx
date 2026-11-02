import { useEffect, useMemo, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { Button } from '@console/components/ui'
import { KeyIcon, PlusIcon } from '@console/components/icons'
import PresetsPanel from '../../components/presets/PresetsPanel'
import PresetEditor from '../../components/presets/PresetEditor'
import { useSpace } from '../../state/space'
import { useShell } from '../shell/Shell'
import { useHeadSlot, usePaneOpen, WorkPane } from '../shell/Pane'

// Presets: what a conversation can install into its own context. The list is the page's own, opened
// from its title row, and a preset has an address, so the back button means what it looks like.
export function PresetsPage() {
  const { t } = useI18n()
  const { key: routedKey } = useParams()
  const navigate = useNavigate()
  const space = useSpace()
  const { phone } = useShell()
  const [creating, setCreating] = useState(false)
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

  // Landing on an empty pane with nothing chosen would show a landing page beside a list of presets
  // that are all one click away, so the first one opens itself. On a phone the list is a drawer over
  // the work, so nothing is opened on somebody's behalf.
  useEffect(() => {
    if (routedKey || creating || phone) return
    const first = items[0]
    if (first) {
      navigate(space.href(`/presets/${encodeURIComponent(first.key)}`), { replace: true })
    }
  }, [routedKey, creating, items, navigate, space, phone])

  return (
    <WorkPane
      label={t('presets.title')}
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
            setCreating(false)
            navigate(space.href(`/presets/${encodeURIComponent(one.key)}`))
          }}
          onNew={() => {
            setCreating(true)
            navigate(space.href('/presets'))
          }}
        />
      }
    >
      {creating || editing ? (
        <PresetEditor
          key={creating ? 'new' : (editing?.id ?? 'new')}
          preset={creating ? null : editing}
          home={homeKey}
          headSlot={head.node}
          onSaved={(saved) => {
            setCreating(false)
            navigate(space.href(`/presets/${encodeURIComponent(saved.key)}`))
          }}
          onDeleted={() => {
            setCreating(false)
            navigate(space.href('/presets'))
          }}
        />
      ) : (
        <div className="ag-empty-main">
          <span className="ag-empty-glyph">
            <KeyIcon size={26} />
          </span>
          <h1 className="ag-empty-title">{t('presets.landingTitle')}</h1>
          <p className="ag-empty-text">{t('presets.landingText')}</p>
          <Button variant="primary" icon={<PlusIcon size={14} />} onClick={() => setCreating(true)}>
            {t('presets.new')}
          </Button>
        </div>
      )}
    </WorkPane>
  )
}
