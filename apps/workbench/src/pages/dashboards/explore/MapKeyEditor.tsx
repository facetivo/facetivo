import { useId, useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { useQuery } from '@tanstack/react-query'
import { Button, IconButton, Input, useLayer } from '@console/components/ui'
import { CloseIcon } from '@console/components/icons'
import { fieldTypeLabels } from '@console/components/dataset/fields/fieldMetadata'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import type { MapKey } from '../../../chart-spec/model/field'

export function MapKeyEditor({ id, anchor, dataset, workspace, path, label, type, list, existing, onApply, onClose }: {
  id: string; anchor: HTMLButtonElement; dataset: string; workspace: string; path: string
  label: string; type: string; list: boolean; existing: MapKey[]
  onApply: (keys: MapKey[]) => void; onClose: () => void
}) {
  const { t, locale } = useI18n()
  const titleId = useId()
  const root = useRef<HTMLFormElement>(null)
  const input = useRef<HTMLInputElement>(null)
  const trigger = useRef(anchor)
  const dismiss = useRef(onClose)
  dismiss.current = onClose
  useLayer({ open: true, rootRef: root, onClose, restoreFocusRef: trigger })
  const [key, setKey] = useState('')
  const [selected, setSelected] = useState<string[]>([])
  const options = useQuery({
    queryKey: ['dataset-map-keys', workspace, dataset, path],
    queryFn: () => api.listMapKeys(dataset, path, workspace), enabled: list, retry: false, staleTime: 60_000,
  })

  useLayoutEffect(() => {
    const element = root.current
    if (!element) return
    const viewport = window.visualViewport
    const place = () => {
      const target = anchor.getBoundingClientRect()
      const leftEdge = viewport?.offsetLeft ?? 0
      const topEdge = viewport?.offsetTop ?? 0
      const rightEdge = leftEdge + (viewport?.width ?? window.innerWidth)
      const bottomEdge = topEdge + (viewport?.height ?? window.innerHeight)
      element.style.maxHeight = `${bottomEdge - topEdge - 16}px`
      const { width, height } = element.getBoundingClientRect()
      const beside = target.right + width + 8 <= rightEdge - 8
      const left = beside ? target.right + 8 : target.right - width
      const top = beside ? target.top : target.bottom + height + 6 <= bottomEdge - 8
        ? target.bottom + 6 : target.top - height - 6
      element.style.left = `${Math.max(leftEdge + 8, Math.min(left, rightEdge - width - 8))}px`
      element.style.top = `${Math.max(topEdge + 8, Math.min(top, bottomEdge - height - 8))}px`
    }
    const outside = (event: PointerEvent) => {
      const target = event.target as Node
      if (!anchor.contains(target) && !element.contains(target)) dismiss.current()
    }
    place()
    input.current?.focus({ preventScroll: true })
    const observer = new ResizeObserver(place)
    observer.observe(element)
    document.addEventListener('pointerdown', outside)
    window.addEventListener('scroll', place, true)
    window.addEventListener('resize', place)
    viewport?.addEventListener('resize', place)
    viewport?.addEventListener('scroll', place)
    return () => {
      observer.disconnect()
      document.removeEventListener('pointerdown', outside)
      window.removeEventListener('scroll', place, true)
      window.removeEventListener('resize', place)
      viewport?.removeEventListener('resize', place)
      viewport?.removeEventListener('scroll', place)
    }
  }, [anchor])

  const value = type === 'text' ? key : key.trim()
  const valid = type === 'text' ? !value.includes('\0')
    : type === 'number' ? /^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?$/.test(value) && Number.isFinite(Number(value))
    : type === 'boolean' ? value === 'true' || value === 'false' : value !== ''
  const typeLabel = fieldTypeLabels[type as keyof typeof fieldTypeLabels]
  const existingValues = new Set(existing.map((entry) => entry.value))
  const known = options.data?.items ?? []
  const matches = known.filter((entry) => entry.toLocaleLowerCase(locale).includes(value.toLocaleLowerCase(locale)))
  const caption = (entry: string) => entry === '' ? t('dashboards.mapEmptyKey') : entry
  const add = (entry: string) => {
    setSelected((previous) => previous.includes(entry) ? previous : [...previous, entry])
    setKey('')
    input.current?.focus()
  }
  const remove = (entry: string) => setSelected((previous) => previous.filter((one) => one !== entry))
  const canAdd = valid && !existingValues.has(value) && !selected.includes(value)
  const canAddEmpty = type === 'text' && !known.includes('') && !existingValues.has('') && !selected.includes('')

  return createPortal(<form id={id} ref={root} className="menu-panel menu-panel-floating wb-explore-map-picker" role="dialog"
    aria-labelledby={titleId} onSubmit={(event) => {
      event.preventDefault()
      if (value && canAdd) add(value)
      else if (!value && selected.length) onApply(selected.map((value) => ({ type, value })))
    }}>
    <header className="wb-map-picker-head">
      <div>
        <strong id={titleId}>{t('dashboards.mapLookup')}</strong>
        <div className="wb-map-picker-name" title={label}>{label}</div>
      </div>
      <IconButton type="button" label={t('common.close')} onClick={onClose}><CloseIcon size={14} /></IconButton>
    </header>
    <div className="wb-map-picker-body">
      <div className="wb-map-picker-entry">
        <Input ref={input} value={key} onChange={(event) => setKey(event.target.value)}
          aria-label={`${t('dashboards.mapKey')} (${typeLabel ? t(typeLabel) : type})`}
          placeholder={t(list ? 'dashboards.mapSearchKeys' : 'dashboards.mapEnterKey')} />
        <Button size="sm" type="button" disabled={!value || !canAdd} onClick={() => add(value)}>{t('dashboards.add')}</Button>
      </div>
      {list && options.isError ? <p className="field-hint" role="status">{t('dashboards.mapKeysUnavailable')}</p> : null}
      {list && options.isPending ? <p className="field-hint" role="status">{t('dashboards.mapKeysLoading')}</p> : null}
      {matches.length || canAddEmpty && !key ? <div role="group" aria-label={t('dashboards.mapKeySuggestions')} className="wb-map-picker-options">
        {matches.map((entry) => {
          const exists = existingValues.has(entry)
          return <label key={entry} className="wb-map-picker-option" title={caption(entry)}>
            <input type="checkbox" checked={exists || selected.includes(entry)} disabled={exists}
              onChange={(event) => event.target.checked
                ? setSelected((previous) => [...previous, entry])
                : remove(entry)} />
            <span>{caption(entry)}</span>
          </label>
        })}
        {canAddEmpty && !key ? <button type="button" className="menu-item" onClick={() => add('')}>{t('dashboards.mapAddEmptyKey')}</button> : null}
      </div> : null}
      {selected.length ? <div role="group" aria-label={t('dashboards.mapSelectedKeys')} className="wb-map-picker-selected">
        {selected.map((entry) => <button type="button" className="wb-map-picker-chip" key={entry}
          title={caption(entry)} aria-label={t('dashboards.mapRemoveKey', { key: caption(entry) })} onClick={() => remove(entry)}>
          <span>{caption(entry)}</span><CloseIcon size={12} />
        </button>)}
      </div> : null}
    </div>
    <footer className="wb-map-picker-footer">
      <Button size="sm" variant="primary" type="button" disabled={!selected.length}
        onClick={() => onApply(selected.map((value) => ({ type, value })))}>{t('dashboards.mapShowKeys', { count: selected.length })}</Button>
    </footer>
  </form>, document.body)
}
