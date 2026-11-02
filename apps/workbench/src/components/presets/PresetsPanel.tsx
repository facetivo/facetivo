import { useMemo, useState } from 'react'
import { Spinner } from '@console/components/ui'
import { KeyIcon, PlusIcon, SearchIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import type { Preset } from '@console/types'
import { PanelBar, PanelSearch } from '../../pages/shell/Pane'

interface Props {
  items: Preset[]
  loading: boolean
  activeKey: string | null
  onSelect: (preset: Preset) => void
  onNew: () => void
}

/**
 * The presets column, beside the editor — the same master-detail shape the agents page has, because
 * a preset is a piece of writing somebody edits for a while rather than a dialog.
 */
export default function PresetsPanel({
  items,
  loading,
  activeKey,
  onSelect,
  onNew,
}: Props) {
  const { t } = useI18n()
  const [search, setSearch] = useState('')
  const query = search.trim().toLowerCase()

  const shown = useMemo(() => {
    if (!query) return items
    return items.filter((one) => `${one.key} ${one.title}`.toLowerCase().includes(query))
  }, [items, query])

  return (
    <>
      <PanelBar
        label={t('presets.title')}
        count={items.length}
        action={
          <button
            type="button"
            className="wb-pane-btn"
            aria-label={t('presets.new')}
            title={t('presets.new')}
            onClick={onNew}
          >
            <PlusIcon size={15} />
          </button>
        }
      />

      <PanelSearch
        value={search}
        onChange={setSearch}
        placeholder={t('presets.search')}
        icon={<SearchIcon size={14} />}
      />

      <div className="wb-pane-scroll">
        {loading ? (
          <div className="wb-blank">
            <Spinner />
          </div>
        ) : items.length === 0 ? (
          <p className="wb-pane-empty">{t('presets.emptyTitle')}</p>
        ) : shown.length === 0 ? (
          <p className="wb-pane-empty">{t('presets.emptyFiltered')}</p>
        ) : (
          shown.map((preset) => {
            const active = preset.key === activeKey
            return (
              <button
                key={preset.id}
                type="button"
                className={`wb-row${active ? ' wb-row-on' : ''}`}
                onClick={() => onSelect(preset)}
                aria-current={active ? 'page' : undefined}
              >
                <span className="wb-row-icon">
                  <KeyIcon size={15} />
                </span>
                <span className="wb-row-text">
                  <span className="wb-row-title">
                    <span className="wb-row-name">{preset.title}</span>
                  </span>
                  <span className="wb-row-meta">
                    /{preset.key} · {t(`presets.kind.${preset.kind}`)}
                  </span>
                </span>
              </button>
            )
          })
        )}
      </div>
    </>
  )
}
