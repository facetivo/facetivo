import { useEffect, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { Button } from '@console/components/ui'
import { KeyIcon, PlusIcon } from '@console/components/icons'
import PresetsPanel from '../../components/presets/PresetsPanel'
import PresetEditor from '../../components/presets/PresetEditor'
import { PhoneMenuButton, useShell } from '../shell/Shell'

// Presets: what a conversation can install into its own context. The list is the page, and a
// preset has an address, so the back button means what it looks like.
export function PresetsPage() {
  const { t } = useI18n()
  const { key: routedKey } = useParams()
  const navigate = useNavigate()
  const { toggleNav } = useShell()
  const [creating, setCreating] = useState(false)

  const presetsQuery = useQuery({
    queryKey: ['presets'],
    queryFn: () => api.listPresets(),
  })
  const spacesQuery = useQuery({
    queryKey: ['presets', 'spaces'],
    queryFn: () => api.presetSpaces(),
    staleTime: 60_000,
  })
  const editing = routedKey
    ? ((presetsQuery.data?.items ?? []).find((one) => one.key === routedKey) ?? null)
    : null

  // Landing on the list with nothing chosen would draw an empty panel beside an empty column, so
  // the first preset opens itself. Creating is the one reason to arrive elsewhere.
  useEffect(() => {
    if (routedKey || creating) return
    const first = presetsQuery.data?.items?.[0]
    if (first) navigate(`/presets/${encodeURIComponent(first.key)}`, { replace: true })
  }, [routedKey, creating, presetsQuery.data, navigate])

  return (
    <>
      <div className="wb-panel">
        <PresetsPanel
          items={presetsQuery.data?.items ?? []}
          loading={presetsQuery.isPending}
          activeKey={routedKey ?? null}
          spaces={spacesQuery.data?.items ?? []}
          onSelect={(one) => {
            setCreating(false)
            navigate(`/presets/${encodeURIComponent(one.key)}`)
          }}
          onNew={() => {
            setCreating(true)
            navigate('/presets')
          }}
          onCollapse={toggleNav}
        />
      </div>
      <main className="wb-main">
        <PhoneMenuButton floating />
        {creating || editing ? (
          <PresetEditor
            key={creating ? 'new' : (editing?.id ?? 'new')}
            preset={creating ? null : editing}
            spaces={spacesQuery.data?.items ?? []}
            onSaved={(saved) => {
              setCreating(false)
              navigate(`/presets/${encodeURIComponent(saved.key)}`)
            }}
            onDeleted={() => {
              setCreating(false)
              navigate('/presets')
            }}
            onBack={() => {
              setCreating(false)
              navigate('/presets')
            }}
          />
        ) : (
          <div className="ag-empty-main">
            <span className="ag-empty-glyph">
              <KeyIcon size={26} />
            </span>
            <h1 className="ag-empty-title">{t('presets.landingTitle')}</h1>
            <p className="ag-empty-text">{t('presets.landingText')}</p>
            <Button
              variant="primary"
              icon={<PlusIcon size={14} />}
              onClick={() => setCreating(true)}
            >
              {t('presets.new')}
            </Button>
          </div>
        )}
      </main>
    </>
  )
}
