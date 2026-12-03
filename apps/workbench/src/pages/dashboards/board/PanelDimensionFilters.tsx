import { useId, useLayoutEffect, useMemo, useRef, useState, type RefObject } from 'react'
import { createPortal } from 'react-dom'
import { Button, Field, Input, Select, useLayer } from '@console/components/ui'
import { FunnelIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import type { DashboardPanel } from '@console/types'
import type { ChartDisplayData, ChartDisplayFilters, ChartDisplayValue } from '../../../chart-spec/render/ChartCard'
import { panelDimensions, type PanelDimension } from './panelDimensions'

export function PanelDimensionFilters({ panel, data, filters, onApply }: {
  panel: DashboardPanel
  data?: ChartDisplayData
  filters?: ChartDisplayFilters
  onApply: (filters: ChartDisplayFilters) => void
}) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const anchor = useRef<HTMLButtonElement>(null)
  const popupId = useId()
  const dimensions = useMemo(() => data ? panelDimensions(panel, data) : [], [panel, data])
  const filtered = Object.values(filters ?? {}).some((one) => one?.length)
  if (!dimensions.length && !filtered) return null
  const label = t('dashboards.panelDimensionFilters')
  return <>
    <button ref={anchor} type="button" className="wb-dashboard-card-act wb-dashboard-dimension-filter"
      aria-label={label} title={label} aria-haspopup="dialog" aria-expanded={open}
      aria-controls={open ? popupId : undefined}
      data-filtered={filtered || undefined}
      aria-description={filtered ? t('dashboards.panelDimensionFiltersActive') : undefined}
      onClick={() => setOpen(!open)}><FunnelIcon size={14} /></button>
    {open ? <DimensionFilterPopover id={popupId} anchor={anchor} dimensions={dimensions} filters={filters}
      onClose={() => setOpen(false)} onApply={(next) => { onApply(next); setOpen(false) }} /> : null}
  </>
}

function DimensionFilterPopover({ id, anchor, dimensions, filters, onClose, onApply }: {
  id: string
  anchor: RefObject<HTMLButtonElement | null>
  dimensions: PanelDimension[]
  filters?: ChartDisplayFilters
  onClose: () => void
  onApply: (filters: ChartDisplayFilters) => void
}) {
  const { t } = useI18n()
  const root = useRef<HTMLDivElement>(null)
  const dismiss = useRef(onClose)
  dismiss.current = onClose
  const close = () => { anchor.current?.focus({ preventScroll: true }); onClose() }
  useLayer({ open: true, rootRef: root, onClose: close, restoreFocus: false })
  useLayoutEffect(() => {
    const popup = root.current
    const button = anchor.current
    if (!popup || !button) return
    const viewport = window.visualViewport
    const place = () => {
      const box = button.getBoundingClientRect()
      const inset = 8
      const gap = 6
      const x = viewport?.offsetLeft ?? 0
      const y = viewport?.offsetTop ?? 0
      const right = x + (viewport?.width ?? window.innerWidth) - inset
      const bottom = y + (viewport?.height ?? window.innerHeight) - inset
      if (box.bottom < y || box.top > bottom + inset || box.right < x || box.left > right + inset) {
        dismiss.current()
        return
      }
      const below = Math.max(0, bottom - box.bottom - gap)
      const above = Math.max(0, box.top - gap - y - inset)
      const over = Math.min(above, popup.scrollHeight) > below
      popup.style.maxWidth = `${right - x - inset}px`
      popup.style.maxHeight = `${over ? above : below}px`
      const { width, height } = popup.getBoundingClientRect()
      popup.style.left = `${Math.max(x + inset, Math.min(box.right - width, right - width))}px`
      popup.style.top = `${over ? box.top - gap - height : box.bottom + gap}px`
    }
    const outside = (event: PointerEvent | FocusEvent) => {
      const target = event.target
      if (target instanceof Node && !button.contains(target) && !popup.contains(target)) dismiss.current()
    }
    place()
    ;(popup.querySelector<HTMLElement>('[data-autofocus], input[type="checkbox"]') ?? popup).focus({ preventScroll: true })
    const resize = new ResizeObserver(place)
    resize.observe(popup)
    resize.observe(button)
    document.addEventListener('pointerdown', outside)
    document.addEventListener('focusin', outside)
    window.addEventListener('scroll', place, true)
    window.addEventListener('resize', place)
    viewport?.addEventListener('scroll', place)
    viewport?.addEventListener('resize', place)
    return () => {
      resize.disconnect()
      document.removeEventListener('pointerdown', outside)
      document.removeEventListener('focusin', outside)
      window.removeEventListener('scroll', place, true)
      window.removeEventListener('resize', place)
      viewport?.removeEventListener('scroll', place)
      viewport?.removeEventListener('resize', place)
    }
  }, [anchor])
  const [selections, setSelections] = useState(() => new Map(Object.entries(filters ?? {})))
  const [field, setField] = useState(() => dimensions.find((one) => selections.has(one.key))?.key ?? dimensions[0]?.key)
  const dimension = dimensions.find((one) => one.key === field) ?? dimensions[0]
  return createPortal(<div id={id} ref={root} className="menu-panel menu-panel-floating wb-dashboard-dimension-popover"
    role="dialog" aria-label={t('dashboards.panelDimensionFilters')} tabIndex={-1}
    onKeyDown={(event) => {
      if (event.key !== 'Tab') return
      const items = event.currentTarget.querySelectorAll<HTMLElement>('button:not(:disabled), input:not(:disabled), select:not(:disabled)')
      if (event.target === (event.shiftKey ? items[0] : items[items.length - 1])) close()
    }}>
    <div className="wb-dashboard-dimension-content">
      {dimension ? <>
        {dimensions.length > 1 ? <Field label={t('dashboards.dimension')}>
          <Select data-autofocus value={dimension.key} onChange={(event) => setField(event.target.value)}>
            {dimensions.map((one) => <option key={one.key} value={one.key}>
              {selections.has(one.key) ? t('dashboards.panelFilteredDimension', { name: one.label }) : one.label}
            </option>)}
          </Select>
        </Field> : <div className="wb-dashboard-dimension-name" title={dimension.label}>{dimension.label}</div>}
        <DimensionValues key={dimension.key} dimension={dimension} selected={selections.get(dimension.key) ?? []}
          onChange={(values) => setSelections((current) => {
            const next = new Map(current)
            if (values.length) next.set(dimension.key, values)
            else next.delete(dimension.key)
            return next
          })} />
      </> : <p className="field-hint">{t('dashboards.panelNoDimensions')}</p>}
    </div>
    <div className="wb-dashboard-dimension-actions">
      <Button size="sm" type="button" variant="ghost" disabled={!selections.size} onClick={() => setSelections(new Map())}>
        {t('dashboards.panelClearDimensions')}
      </Button>
      <Button size="sm" type="button" variant="primary" onClick={() => {
        anchor.current?.focus({ preventScroll: true })
        onApply(Object.fromEntries(selections))
      }}>
        {t('dashboards.apply')}
      </Button>
    </div>
  </div>, document.body)
}

function DimensionValues({ dimension, selected, onChange }: {
  dimension: PanelDimension
  selected: readonly ChartDisplayValue[]
  onChange: (values: ChartDisplayValue[]) => void
}) {
  const { t, locale } = useI18n()
  const [input, setInput] = useState('')
  const label = (value: ChartDisplayValue) => typeof value === 'boolean' ? t(value ? 'dashboards.filterTrue' : 'dashboards.filterFalse')
    : value === '' ? t('dashboards.filterEmptyString') : value === null ? t('workbench.chartLegendBlank') : String(value)
  const options = [...new Set([...selected, ...dimension.values])]
  const term = input.trim().toLocaleLowerCase(locale)
  const matches = options.filter((one) => label(one).toLocaleLowerCase(locale).includes(term))
  return <>
    {options.length > 8 ? <Input data-autofocus aria-label={t('dashboards.filterSearchValues')} placeholder={t('dashboards.filterSearchValues')}
      value={input} onChange={(event) => setInput(event.target.value)} /> : null}
    {matches.length ? <div className="wb-dashboard-filter-options wb-dashboard-dimension-options">
      {matches.map((one) => <label className="dashboard-field" key={JSON.stringify(one)}>
        <input type="checkbox" checked={selected.includes(one)}
          onChange={() => onChange(selected.includes(one) ? selected.filter((value) => value !== one) : [...selected, one])} />
        <span title={label(one)}>{label(one)}</span>
      </label>)}
    </div> : <p className="field-hint">{t(term ? 'common.nothingMatches' : 'dashboards.panelNoDimensionValues')}</p>}
  </>
}
