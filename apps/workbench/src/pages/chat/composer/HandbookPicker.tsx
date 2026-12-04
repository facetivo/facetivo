import { useState, type KeyboardEvent, type RefObject } from 'react'
import { createPortal } from 'react-dom'
import { useInfiniteQuery } from '@tanstack/react-query'
import { BookOpenIcon, CheckIcon, CloseIcon, PlusIcon, SearchIcon } from '@console/components/icons'
import { Button, Spinner, Tabs } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import type { BriefSummary, HandbookDefaults, Preset } from '@console/types'
import { nextPage, useDirectoryQuery, useLoaded } from '../../../paging'
import { usePickerPopover } from './ChatControls'
import type { StagedPreset } from './ChatComposer'

export const MAX_BRIEFS_PER_MESSAGE = 5

const categories = ['briefs', 'playbooks', 'guidelines'] as const
type Category = typeof categories[number]
type BriefOption = Pick<BriefSummary, 'id' | 'title' | 'version'>

export function HandbookPicker({ home, briefs, defaults, defaultBriefs, onToggleBrief, available, installed, staged, onStage, onUnstage, onDrop, disabled, composer }: {
  home: string
  briefs: BriefOption[]
  defaults?: HandbookDefaults
  defaultBriefs: BriefOption[]
  onToggleBrief: (brief: BriefOption) => void
  available: Preset[]
  installed: Preset[]
  staged: StagedPreset[]
  onStage: (preset: Preset) => void
  onUnstage: (preset: StagedPreset) => void
  onDrop: (preset: Preset) => void
  disabled: boolean
  composer: RefObject<HTMLElement | null>
}) {
  const { t, errorText, locale } = useI18n()
  const { open, setOpen, trigger, panel, panelId, anchor, close, onKeyDown } = usePickerPopover(22, composer)
  const [category, setCategory] = useState<Category>('briefs')
  const [searches, setSearches] = useState<Record<Category, string>>({ briefs: '', playbooks: '', guidelines: '' })
  const query = useDirectoryQuery(searches.briefs)
  const catalog = useInfiniteQuery({
    queryKey: ['briefs', home, 'composer', query],
    queryFn: ({ pageParam }) => api.listBriefs({ home, q: query, published: true, page: pageParam, pageSize: 25 }),
    initialPageParam: 1,
    getNextPageParam: nextPage,
    enabled: open && category === 'briefs',
  })
  const listed = useLoaded(catalog.data)
  const loadingBriefs = searches.briefs.trim() !== query || catalog.isPending
  const kind = category === 'playbooks' ? 'playbook' : 'guideline'
  const pending = new Map(staged.map((one) => [one.key, one]))
  const queuedPlaybook = staged.find((one) => one.kind === 'playbook' && one.action === 'install')
  const inUse = new Set(installed.map((one) => one.key))
  const term = searches[category].trim().toLocaleLowerCase(locale)
  const defaultBriefIds = new Set(defaultBriefs.map(({ id }) => id))
  const topBriefs = defaultBriefs.filter((brief) => brief.title.toLocaleLowerCase(locale).includes(term))
  const choicesBriefs = [...topBriefs, ...listed.filter((brief) => !topBriefs.some((one) => one.id === brief.id))]
  const defaultPresetIds = new Set([defaults?.playbookId, ...(defaults?.guidelineIds ?? [])])
  const choices = [...available, ...installed.filter((one) => !available.some((other) => one.id === other.id))]
  const presets = choices.filter((one) => one.kind === kind && (one.enabled || inUse.has(one.key)) &&
    [one.title, one.key].some((value) => value.toLocaleLowerCase(locale).includes(term)))
  const searchLabel = t('handbook.search', { category: t(`handbook.${category}`) })
  const pickerLabel = t('handbook.openPicker')
  const atLimit = briefs.length >= MAX_BRIEFS_PER_MESSAGE
  const status = t('handbook.briefsLimit', { count: MAX_BRIEFS_PER_MESSAGE })
  const empty = t(category === 'briefs' ? 'handbook.emptyBriefs' : category === 'playbooks' ? 'handbook.emptyPlaybooks' : 'handbook.emptyGuidelines')
  const moveToResults = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.nativeEvent.isComposing || (event.key !== 'ArrowDown' && event.key !== 'Enter')) return
    if (category === 'briefs' && loadingBriefs) return
    const first = panel.current?.querySelector<HTMLButtonElement>('[data-handbook-result]:not(:disabled)')
    if (!first) return
    event.preventDefault()
    if (event.key === 'Enter') first.click()
    else first.focus()
  }

  return <>
    <button ref={trigger} type="button" className="wb-composer-more" aria-label={pickerLabel} title={pickerLabel}
      aria-haspopup="dialog" aria-expanded={open} aria-controls={open ? panelId : undefined} disabled={disabled}
      onClick={() => setOpen(!open)} onKeyDown={(event) => {
        if (open || event.key !== 'ArrowDown') return
        event.preventDefault()
        setOpen(true)
      }}><BookOpenIcon size={17} /></button>
    {open && anchor ? createPortal(<>
      <button type="button" className="wb-popover-scrim" tabIndex={-1} aria-label={t('common.close')} onClick={close} />
      <div ref={panel} id={panelId} className="wb-popover wb-content-chat wb-composer-menu wb-handbook-picker"
        style={anchor} role="dialog" aria-modal="true" aria-label={t('handbook.title')} onKeyDown={onKeyDown}>
        <Tabs value={category} onChange={setCategory} label={t('handbook.sections')} className="wb-handbook-picker-tabs"
          items={categories.map((value) => ({ value, label: t(`handbook.${value}`) }))} />
        <label className="wb-composer-preset-search">
          <SearchIcon size={15} />
          <input data-picker-focus aria-label={searchLabel} placeholder={searchLabel} value={searches[category]} onKeyDown={moveToResults}
            onChange={(event) => setSearches({ ...searches, [category]: event.target.value })} />
        </label>
        <div className="wb-composer-preset-menu" aria-busy={category === 'briefs' && (loadingBriefs || catalog.isFetching) || undefined}>
          {category === 'briefs' ? <div className="wb-popover-group">
            {loadingBriefs ? <div className="wb-composer-menu-empty"><Spinner /></div> : <>
              {catalog.isError ? <div className="wb-composer-menu-empty" role="alert">
                <p>{errorText(catalog.error)}</p><Button size="sm" onClick={() => void catalog.refetch()}>{t('common.retry')}</Button>
              </div> : null}
              {catalog.isSuccess && !choicesBriefs.length ? <p className="wb-composer-menu-empty">{term ? t('common.nothingMatches') : empty}</p> : null}
              {choicesBriefs.map((brief) => {
                const selected = briefs.some((one) => one.id === brief.id)
                const label = t(selected ? 'handbook.removeEntry' : 'handbook.citeBrief', { title: brief.title })
                return <button key={brief.id} type="button" className="wb-popover-row wb-composer-preset-row" data-handbook-result
                  aria-label={label} aria-pressed={selected} title={brief.title} disabled={disabled || atLimit && !selected}
                  onClick={() => onToggleBrief(brief)}>
                  <span className="wb-popover-row-title">{brief.title}</span>
                  {defaultBriefIds.has(brief.id) ? <span className="wb-composer-preset-status">{t('handbook.defaultReference')}</span> : null}
                  {selected ? <CheckIcon size={15} /> : <PlusIcon size={15} />}
                </button>
              })}
              {catalog.hasNextPage ? <Button size="sm" variant="ghost" loading={catalog.isFetchingNextPage}
                onClick={() => void catalog.fetchNextPage()}>{t('common.loadMore')}</Button> : null}
            </>}
          </div> : <div className="wb-popover-group">
            {presets.map((preset) => {
              const queued = pending.get(preset.key)
              const active = inUse.has(preset.key)
              const action = queued || active ? 'handbook.removeEntry' : kind === 'playbook' ? 'handbook.usePlaybook' : 'handbook.addGuideline'
              const selectionStatus = queued?.action === 'drop' ? 'workbench.presetPendingDrop' : queued ? 'handbook.queued'
                : kind === 'playbook' && queuedPlaybook ? 'handbook.replacedOnSend'
                  : defaultPresetIds.has(preset.id) ? 'handbook.appliedByDefault' : 'handbook.active'
              return <button key={preset.id} type="button" className="wb-popover-row wb-composer-preset-row" data-handbook-result
                aria-label={t(action, { title: preset.title })} aria-pressed={Boolean(queued || active)}
                title={preset.title} disabled={disabled} onClick={() => {
                  if (queued) onUnstage(queued)
                  else if (active) onDrop(preset)
                  else onStage(preset)
                }}>
                <span className="wb-popover-row-title">{preset.title}</span>
                {queued || active ? <>
                  <span className="wb-composer-preset-status">{t(selectionStatus)}</span><CloseIcon size={14} />
                </> : <PlusIcon size={15} />}
              </button>
            })}
            {!presets.length ? <p className="wb-composer-menu-empty">{term ? t('common.nothingMatches') : empty}</p> : null}
          </div>}
        </div>
        {category === 'briefs' && atLimit ? <p className="wb-handbook-picker-limit" role="status">{status}</p> : null}
      </div>
    </>, document.body) : null}
  </>
}
