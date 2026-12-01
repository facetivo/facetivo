import { useEffect, useRef, useState } from 'react'
import type { KeyboardEvent } from 'react'
import { createPortal } from 'react-dom'
import { Input, useLayer } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { loadZones, matchZones } from '@console/lib/zones'
import type { ZoneChoice } from '@console/lib/zones'

/**
 * The field that names the clock a reading was written by.
 *
 * A name is the contract — an IANA name is what every engine is given, and it is what the platform
 * stores — so this is a text input first: anything typed is the value. The list is help: it shows
 * the catalogue with the offset each zone keeps today, and it answers to a name, a city or a clock,
 * because "somewhere at +08:00" is how somebody remembers a zone they cannot spell.
 *
 * The panel is portaled: the column table clips its rows, and a list of four hundred zones would be
 * cut off at the row boundary.
 */
export function ZonePicker({
  id,
  value,
  onChange,
  invalid,
}: {
  id: string
  value: string
  onChange: (zone: string) => void
  invalid?: boolean
}) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [active, setActive] = useState(0)
  const [catalogue, setCatalogue] = useState<ZoneChoice[]>([])
  const [position, setPosition] = useState({ top: 0, left: 0, width: 0 })
  const boxRef = useRef<HTMLDivElement>(null)
  const panelRef = useRef<HTMLDivElement>(null)
  const activeRef = useRef<HTMLButtonElement>(null)
  useLayer({ open: open && catalogue.length > 0, rootRef: panelRef, onClose: () => setOpen(false) })

  // One request for the whole session, shared by every picker on the page.
  useEffect(() => {
    let live = true
    loadZones().then((zones) => {
      if (live) setCatalogue(zones)
    })
    return () => {
      live = false
    }
  }, [])

  const shown = matchZones(catalogue, query)
  const current = catalogue.find((zone) => zone.name === value)

  // Opening shows the whole catalogue, with the row already selected in hand: somebody who opens
  // the list and presses Enter means the zone that is in the field, not the first one alphabetically.
  const openAll = () => {
    if (!catalogue.length) return
    setQuery('')
    setActive(Math.max(0, catalogue.findIndex((zone) => zone.name === value)))
    setOpen(true)
  }

  useEffect(() => {
    if (!open) return
    const dialog = boxRef.current?.closest('[role="dialog"]')
    const place = () => {
      const field = boxRef.current?.querySelector('input') ?? boxRef.current
      const rect = field?.getBoundingClientRect()
      if (!rect) return
      const height = panelRef.current?.offsetHeight ?? 240
      const below = rect.bottom + 4 + height <= window.innerHeight - 8
      setPosition({
        top: below ? rect.bottom + 4 : Math.max(8, rect.top - 4 - height),
        left: rect.left,
        width: rect.width,
      })
    }
    place()
    const onPointerDown = (event: MouseEvent) => {
      const target = event.target as Node
      if (boxRef.current?.contains(target) || panelRef.current?.contains(target)) return
      setOpen(false)
    }
    window.addEventListener('scroll', place, true)
    window.addEventListener('resize', place)
    dialog?.addEventListener('animationend', place)
    document.addEventListener('mousedown', onPointerDown)
    return () => {
      window.removeEventListener('scroll', place, true)
      window.removeEventListener('resize', place)
      dialog?.removeEventListener('animationend', place)
      document.removeEventListener('mousedown', onPointerDown)
    }
  }, [open])

  useEffect(() => {
    if (open) activeRef.current?.scrollIntoView({ block: 'nearest' })
  }, [open, active])

  const pick = (zone: string) => {
    onChange(zone)
    setQuery('')
    setOpen(false)
    boxRef.current?.querySelector('input')?.focus()
  }

  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'Escape') {
      if (!open) return
      // The field sits in a dialog, and closing the list must not close the dialog with it.
      event.stopPropagation()
      event.preventDefault()
      setOpen(false)
      return
    }
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault()
      if (!open) {
        openAll()
        return
      }
      setActive((index) =>
        event.key === 'ArrowDown'
          ? Math.min(index + 1, shown.length - 1)
          : Math.max(index - 1, 0),
      )
      return
    }
    if (event.key === 'Enter' && open && shown[active]) {
      event.preventDefault()
      pick(shown[active].name)
    }
  }

  return (
    <div className="zone-picker" ref={boxRef}>
      <Input
        id={id}
        className="mono"
        value={value}
        placeholder="Asia/Shanghai"
        role="combobox"
        aria-expanded={open}
        aria-controls={`${id}-list`}
        aria-autocomplete="list"
        autoComplete="off"
        spellCheck={false}
        invalid={invalid}
        onChange={(event) => {
          onChange(event.target.value.trim())
          setQuery(event.target.value)
          setActive(0)
          setOpen(true)
        }}
        onFocus={openAll}
        // Picking a zone leaves the field focused, and a focused field gets no second focus event:
        // without this, the click after a pick would open nothing.
        onClick={openAll}
        onKeyDown={onKeyDown}
      />
      {current ? (
        <span className="zone-offset" aria-hidden="true">
          UTC{current.offset}
        </span>
      ) : null}
      {open && catalogue.length > 0
        ? createPortal(
            <div
              ref={panelRef}
              id={`${id}-list`}
              className="zone-panel"
              role="listbox"
              style={{ top: position.top, left: position.left, minWidth: position.width }}
            >
              {shown.length === 0 ? (
                <p className="zone-none">{t('datasets.timeZoneNone')}</p>
              ) : (
                shown.map((zone, index) => (
                  <button
                    key={zone.name}
                    ref={index === active ? activeRef : undefined}
                    type="button"
                    role="option"
                    aria-selected={zone.name === value}
                    className={
                      'zone-option' +
                      (index === active ? ' zone-option-active' : '') +
                      (zone.name === value ? ' zone-option-current' : '')
                    }
                    // The input keeps the focus, so the keyboard stays where the typing goes.
                    onMouseDown={(event) => event.preventDefault()}
                    onMouseEnter={() => setActive(index)}
                    onClick={() => pick(zone.name)}
                  >
                    <span className="zone-option-name">{zone.name}</span>
                    <span className="zone-option-offset">UTC{zone.offset}</span>
                  </button>
                ))
              )}
            </div>,
            document.body,
          )
        : null}
    </div>
  )
}
