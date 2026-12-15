import { useId, useLayoutEffect, useRef, useState, type KeyboardEvent } from 'react'
import { createPortal } from 'react-dom'
import { ChevronLeftIcon, ChevronRightIcon } from '@console/components/icons'
import { comboboxPosition, useLayer } from '@console/components/ui'
import { aggregationLabel } from '@console/components/dataset/fields/aggregations'
import { fieldTooltip } from '@console/components/dataset/fields/fieldMetadata'
import { useI18n } from '@console/i18n'

export type FieldChoice = {
  name: string
  label: string
  group?: string
} & ({ onSelect: () => void } | { methods: string[]; onAggregate: (method: string) => void })

export type PickerSlot = 'rows' | 'columns' | 'measures'

export interface FieldPickerTarget {
  anchor: HTMLButtonElement
  slot: PickerSlot
  field?: string
  sidebar?: boolean
}

/** Slot buttons start at the search list. A known field (sidebar or drop) starts at its methods. */
export function FieldPicker({ id, target, choices, onClose }: {
  id: string
  target: FieldPickerTarget
  choices: FieldChoice[]
  onClose: () => void
}) {
  const { t, locale } = useI18n()
  const { anchor, slot, field } = target
  const listId = useId()
  const panel = useRef<HTMLDivElement>(null)
  const trigger = useRef(anchor)
  const search = useRef<HTMLInputElement>(null)
  const list = useRef<HTMLDivElement>(null)
  const dismiss = useRef(onClose)
  dismiss.current = onClose
  useLayer({ open: true, rootRef: panel, onClose, restoreFocusRef: trigger })
  const [query, setQuery] = useState('')
  const [cursor, setCursor] = useState(-1)
  const [path, setPath] = useState(field)
  const previous = useRef({ cursor: 0, scroll: 0 })
  const current = path ? choices.find((choice) => choice.name === path && 'methods' in choice) : undefined
  const needle = query.trim().toLocaleLowerCase(locale)
  const options: FieldChoice[] = current && 'methods' in current
    ? current.methods.map((method) => ({
      name: method, label: aggregationLabel(method, t), onSelect: () => current.onAggregate(method),
    }))
    : choices.filter(({ label, name }) => !needle || `${label} ${name}`.toLocaleLowerCase(locale).includes(needle))
  const label = current ? `${current.label} · ${t('dashboards.aggregate')}`
    : t(slot === 'measures' ? 'dashboards.searchMeasures' : 'dashboards.searchFields')

  useLayoutEffect(() => {
    const popup = panel.current
    if (!popup) return
    const place = (event?: Event) => {
      if (event?.target instanceof Node && popup.contains(event.target)) return
      const rect = anchor.getBoundingClientRect()
      if (!anchor.isConnected || rect.bottom < 0 || rect.top > window.innerHeight || anchor.closest('[hidden], [inert]')) {
        dismiss.current()
        return
      }
      const box = comboboxPosition(rect, 312)
      Object.assign(popup.style, {
        left: `${box.left}px`, width: `${box.width}px`, maxHeight: box.maxHeight,
        top: box.top == null ? '' : `${box.top}px`, bottom: box.bottom == null ? '' : `${box.bottom}px`,
      })
    }
    const outside = (event: PointerEvent) => {
      const node = event.target as Node
      if (!anchor.contains(node) && !popup.contains(node)) dismiss.current()
    }
    place()
    window.addEventListener('scroll', place, true)
    window.addEventListener('resize', place)
    document.addEventListener('pointerdown', outside)
    return () => {
      window.removeEventListener('scroll', place, true)
      window.removeEventListener('resize', place)
      document.removeEventListener('pointerdown', outside)
    }
  }, [anchor])

  useLayoutEffect(() => {
    const control = path ? list.current : search.current
    control?.focus({ preventScroll: true })
    if (list.current) list.current.scrollTop = path ? 0 : previous.current.scroll
  }, [path])

  const choose = (option: FieldChoice) => {
    if ('methods' in option) {
      previous.current = { cursor, scroll: list.current?.scrollTop ?? 0 }
      setPath(option.name)
      setCursor(-1)
      return
    }
    const fieldName = anchor.previousElementSibling
    const chips = anchor.closest('.wb-explore-chips')
    onClose()
    option.onSelect()
    requestAnimationFrame(() => {
      if (anchor.isConnected) return
      const fallback = fieldName instanceof HTMLButtonElement ? fieldName : chips?.querySelector<HTMLButtonElement>('.wb-explore-chip:last-of-type .wb-explore-chip-pick-main')
      fallback?.focus({ preventScroll: true })
    })
  }
  const back = () => {
    setPath(undefined)
    setCursor(previous.current.cursor)
  }
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.nativeEvent.isComposing) return
    if (event.key === 'Tab') {
      onClose()
      anchor.focus({ preventScroll: true })
      return
    }
    if (current && !field && (event.key === 'Escape' || event.key === 'ArrowLeft' && cursor <= 0)) {
      event.preventDefault()
      event.stopPropagation()
      back()
      return
    }
    if (!options.length) return
    const last = options.length - 1
    const step = current ? 2 : 1
    let next: number
    switch (event.key) {
      case 'ArrowUp': next = cursor < 0 ? last : cursor < step ? last - (last - cursor) % step : cursor - step; break
      case 'ArrowDown': next = cursor < 0 ? 0 : cursor + step > last ? cursor % step : cursor + step; break
      case 'ArrowLeft':
        if (!current) return
        next = Math.max(0, cursor - 1)
        break
      case 'ArrowRight':
        if (!current) return
        next = Math.min(cursor + 1, last)
        break
      case 'Home': next = 0; break
      case 'End': next = last; break
      case 'Enter':
        event.preventDefault()
        if (options[cursor]) choose(options[cursor])
        return
      default: return
    }
    event.preventDefault()
    setCursor(next)
    if (next === 0 && list.current) list.current.scrollTop = 0
    else document.getElementById(`${listId}-${next}`)?.scrollIntoView?.({ block: 'nearest' })
  }
  const active = options[cursor] ? `${listId}-${cursor}` : undefined
  return createPortal(
    <div id={id} ref={panel} className="combo-panel wb-explore-fields-menu" role="dialog" aria-label={label} onKeyDown={onKeyDown}>
      {current ? <div className="wb-field-method-heading">
        {!field ? <button type="button" className="icon-btn" tabIndex={-1} aria-label={t('common.back')} title={t('common.back')}
          onClick={back}><ChevronLeftIcon size={14} /></button> : null}
        <strong title={fieldTooltip(current.label, current.name)}>{current.label}</strong>
        <span>{t('dashboards.aggregate')}</span>
      </div> : <input ref={search} className="combo-search" role="combobox" aria-expanded="true"
        aria-label={label} aria-autocomplete="list" aria-controls={listId} aria-activedescendant={active}
        placeholder={label} value={query} onChange={(event) => {
          setQuery(event.target.value)
          setCursor(event.target.value.trim() ? 0 : -1)
          if (list.current) list.current.scrollTop = 0
        }} />}
      <div id={listId} ref={list} className="combo-list" role="listbox" aria-label={label}
        tabIndex={current ? -1 : undefined} aria-activedescendant={current ? active : undefined}>
        {!options.length ? <p className="combo-empty" role="status">{t('common.nothingMatches')}</p> : null}
        {options.map((option, index) => <div key={`${option.group ?? ''}:${option.name}`} role="presentation">
          {option.group && option.group !== options[index - 1]?.group ?
            <div className="wb-field-choice-group" aria-hidden="true">{option.group}</div> : null}
          <button type="button" role="option" id={`${listId}-${index}`} tabIndex={-1}
            aria-description={option.group}
            aria-selected={index === cursor} title={current ? option.label : fieldTooltip(option.label, option.name)}
            className={index === cursor ? 'combo-option combo-option-active' : 'combo-option'}
            onMouseMove={() => { if (index !== cursor) setCursor(index) }} onMouseDown={(event) => event.preventDefault()} onClick={() => choose(option)}>
            <span>{option.label}</span>
            {'methods' in option ? <ChevronRightIcon size={14} /> : null}
          </button>
        </div>)}
      </div>
    </div>, document.body,
  )
}
