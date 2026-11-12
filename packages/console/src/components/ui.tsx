import { useEffect, useId, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import type {
  ButtonHTMLAttributes,
  InputHTMLAttributes,
  KeyboardEvent as ReactKeyboardEvent,
  ReactNode,
  SelectHTMLAttributes,
} from 'react'
import { avatarTone, initials } from '../lib/format'
import { useI18n } from '../i18n'
import { AlertIcon, CheckIcon, ChevronDownIcon, ChevronLeftIcon, ChevronRightIcon, CloseIcon } from './icons'
import type { UserStatus } from '../types'

export function cn(...values: Array<string | false | null | undefined>): string {
  return values.filter(Boolean).join(' ')
}

type ButtonVariant = 'primary' | 'secondary' | 'ghost' | 'danger'

interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant
  size?: 'sm' | 'md'
  loading?: boolean
  icon?: ReactNode
}

export function Button({
  variant = 'secondary',
  size = 'md',
  loading = false,
  icon,
  className,
  children,
  disabled,
  ...rest
}: ButtonProps) {
  return (
    <button
      className={cn('btn', `btn-${variant}`, size === 'sm' && 'btn-sm', className)}
      disabled={disabled || loading}
      {...rest}
    >
      {loading ? <span className="spinner" aria-hidden="true" /> : icon}
      {children}
    </button>
  )
}

export function IconButton({
  label,
  className,
  children,
  ...rest
}: ButtonHTMLAttributes<HTMLButtonElement> & { label: string }) {
  return (
    <button className={cn('icon-btn', className)} aria-label={label} title={label} {...rest}>
      {children}
    </button>
  )
}

interface FieldProps {
  label: string
  htmlFor?: string
  hint?: string
  error?: string
  children: ReactNode
}

export function Field({ label, htmlFor, hint, error, children }: FieldProps) {
  return (
    <div className="field">
      <label className="field-label" htmlFor={htmlFor}>
        {label}
      </label>
      {children}
      {error ? (
        <p className="field-error">
          <AlertIcon size={13} />
          {error}
        </p>
      ) : hint ? (
        <p className="field-hint">{hint}</p>
      ) : null}
    </div>
  )
}

interface InputProps extends InputHTMLAttributes<HTMLInputElement> {
  invalid?: boolean
}

export function Input({ invalid, className, ...rest }: InputProps) {
  return <input className={cn('input', invalid && 'input-invalid', className)} {...rest} />
}

interface SelectProps extends SelectHTMLAttributes<HTMLSelectElement> {
  invalid?: boolean
}

export function Select({ invalid, className, children, ...rest }: SelectProps) {
  return (
    <div className={cn('select-wrap', invalid && 'input-invalid')}>
      <select className={cn('select', className)} {...rest}>
        {children}
      </select>
      <ChevronDownIcon size={14} className="select-caret" />
    </div>
  )
}

export interface ComboboxOption {
  value: string
  label: string
  disabled?: boolean
  /** What else this option answers to — a slug, an id, a second name. A list of datasets is
   *  searched by the words in it, and the value is usually not one of them. */
  keywords?: string
}

interface ComboboxProps {
  value: string
  onChange: (value: string) => void
  options: ComboboxOption[]
  id?: string
  invalid?: boolean
  disabled?: boolean
  /** Shown when nothing is chosen yet. */
  placeholder?: string
  /**
   * Type straight into the control rather than opening it first. A filter for a list of names is
   * typed, not browsed: the panel follows the typing instead of the other way round.
   */
  editable?: boolean
  'aria-label'?: string
  className?: string
}

// A list long enough to scroll is a list nobody finds a name in by scrolling. This is the select for
// those: the same button, and a panel with a filter line and the keyboard. The panel is drawn in a
// portal against the button's own rectangle, because the place these live — a dialog body that
// scrolls, a table cell — would clip it otherwise.
export function Combobox({
  value,
  onChange,
  options,
  id,
  invalid,
  disabled,
  placeholder,
  className,
  editable = false,
  'aria-label': ariaLabel,
}: ComboboxProps) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [cursor, setCursor] = useState(0)
  const [at, setAt] = useState<{ left: number; width: number; top?: number; bottom?: number }>(
    { left: 0, width: 0, top: 0 },
  )
  const listId = useId()
  const buttonRef = useRef<HTMLButtonElement>(null)
  // Whichever control is on screen is what the panel hangs from.
  const typedRef = useRef<HTMLInputElement>(null)
  const panelRef = useRef<HTMLDivElement>(null)
  const inputRef = useRef<HTMLInputElement>(null)

  const chosen = options.find((option) => option.value === value)
  const asked = query.trim().toLowerCase()
  const shown = asked
    ? options.filter((option) =>
        `${option.label} ${option.keywords ?? ''} ${option.value}`.toLowerCase().includes(asked))
    : options

  // Opening measures the button: the panel is fixed, so where it goes has to be decided at the
  // moment it is put there rather than by the layout it is leaving.
  const openPanel = () => {
    const box = (editable ? typedRef.current : buttonRef.current)?.getBoundingClientRect()
    if (!box) return
    // Downward, unless the button is near the bottom of the window and there is more room above it:
    // a panel that opens off the screen has to be scrolled to before it can be read.
    const below = window.innerHeight - box.bottom
    setAt(
      below < 220 && box.top > below
        ? { left: box.left, width: box.width, bottom: window.innerHeight - box.top + 4 }
        : { left: box.left, width: box.width, top: box.bottom + 4 },
    )
    // Only a real choice becomes the text: the "any" option is a label, not a value somebody typed.
    setQuery(editable && value ? (chosen?.label ?? '') : '')
    setCursor(Math.max(0, options.findIndex((option) => option.value === value)))
    setOpen(true)
  }

  const close = () => setOpen(false)

  const pick = (option: ComboboxOption) => {
    if (option.disabled) return
    onChange(option.value)
    close()
    ;(editable ? typedRef.current : buttonRef.current)?.focus()
  }

  useEffect(() => {
    if (!open) return
    // Editable: the control is the field. A second field in the panel would be the same text typed
    // into two boxes, one of them a few pixels below the other.
    inputRef.current?.focus()
    // A panel anchored to a rectangle is wrong the moment that rectangle moves, and closing is
    // better than a list floating over what it no longer belongs to. The list's own scrolling is
    // not that: it is the one place inside the panel where things move.
    const onMove = (event: Event) => {
      if (panelRef.current?.contains(event.target as Node)) return
      close()
    }
    const onDown = (event: MouseEvent) => {
      const target = event.target as Node
      const control = editable ? typedRef.current : buttonRef.current
      if (panelRef.current?.contains(target) || control?.contains(target)) return
      close()
    }
    window.addEventListener('resize', onMove)
    window.addEventListener('scroll', onMove, true)
    document.addEventListener('mousedown', onDown)
    return () => {
      window.removeEventListener('resize', onMove)
      window.removeEventListener('scroll', onMove, true)
      document.removeEventListener('mousedown', onDown)
    }
  }, [open])

  const step = (by: 1 | -1) => {
    if (shown.length === 0) return
    let next = cursor
    for (let moved = 0; moved < shown.length; moved++) {
      next = (next + by + shown.length) % shown.length
      if (!shown[next].disabled) break
    }
    setCursor(next)
  }

  const onKeyDown = (event: ReactKeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'ArrowDown') {
      event.preventDefault()
      step(1)
      return
    }
    if (event.key === 'ArrowUp') {
      event.preventDefault()
      step(-1)
      return
    }
    if (event.key === 'Enter') {
      event.preventDefault()
      const option = shown[cursor]
      if (option) pick(option)
      return
    }
    if (event.key === 'Escape' || event.key === 'Tab') {
      event.preventDefault()
      close()
      ;(editable ? typedRef.current : buttonRef.current)?.focus()
    }
  }

  return (
    <div className={cn('combo', invalid && 'input-invalid', className)}>
      {editable ? (
        <input
          ref={typedRef}
          id={id}
          type="text"
          className="combo-btn combo-typed"
          disabled={disabled}
          value={open ? query : (chosen?.label ?? '')}
          placeholder={placeholder ?? ''}
          role="combobox"
          aria-expanded={open}
          aria-controls={open ? listId : undefined}
          aria-label={ariaLabel}
          onChange={(event) => {
            if (!open) setOpen(true)
            setQuery(event.target.value)
            setCursor(0)
            // The panel follows a value typed into a closed control: it has to be measured again.
            const box = typedRef.current?.getBoundingClientRect()
            if (box && !open) {
              const below = window.innerHeight - box.bottom
              setAt(below < 220 && box.top > below
                ? { left: box.left, width: box.width, bottom: window.innerHeight - box.top + 4 }
                : { left: box.left, width: box.width, top: box.bottom + 4 })
            }
          }}
          onClick={() => { if (!open) openPanel() }}
          onKeyDown={onKeyDown}
        />
      ) : (
        <button
          ref={buttonRef}
          id={id}
          type="button"
          className="combo-btn"
          disabled={disabled}
          aria-haspopup="listbox"
          aria-expanded={open}
          aria-label={ariaLabel}
          onClick={() => (open ? close() : openPanel())}
        >
          <span className={cn('combo-value', !chosen && 'combo-placeholder')}>
            {chosen?.label ?? placeholder ?? ''}
          </span>
          <ChevronDownIcon size={14} className="select-caret" />
        </button>
      )}
      {open
        ? createPortal(
            <div
              ref={panelRef}
              className="combo-panel"
              style={{
                left: at.left,
                top: at.top,
                bottom: at.bottom,
                width: Math.max(at.width, 180),
                maxHeight: at.bottom === undefined ? undefined : at.bottom - 12,
              }}
            >
              {editable ? null : <input
                ref={inputRef}
                className="combo-search"
                value={query}
                placeholder={t('common.filterOptions')}
                aria-label={t('common.filterOptions')}
                role="combobox"
                aria-expanded="true"
                aria-controls={listId}
                onChange={(event) => {
                  setQuery(event.target.value)
                  setCursor(0)
                }}
                onKeyDown={onKeyDown}
              />}
              <div id={listId} role="listbox" className="combo-list">
                {shown.length === 0 ? (
                  <p className="combo-empty">{t('common.nothingMatches')}</p>
                ) : (
                  shown.map((option, index) => (
                    <button
                      key={option.value}
                      type="button"
                      role="option"
                      aria-selected={option.value === value}
                      disabled={option.disabled}
                      className={cn('combo-option', index === cursor && 'combo-option-active',
                        option.value === value && 'combo-option-chosen')}
                      onMouseEnter={() => setCursor(index)}
                      onClick={() => pick(option)}
                    >
                      {option.label}
                      {option.value === value ? <CheckIcon size={12} /> : null}
                    </button>
                  ))
                )}
              </div>
            </div>,
            document.body,
          )
        : null}
    </div>
  )
}

export function Avatar({
  name,
  size = 30,
  plain = false,
}: {
  name: string
  size?: number
  plain?: boolean
}) {
  return (
    <span
      className={cn('avatar', plain ? 'avatar-plain' : `avatar-${avatarTone(name)}`)}
      style={{ width: size, height: size, fontSize: Math.round(size * 0.36) }}
      aria-hidden="true"
    >
      {initials(name)}
    </span>
  )
}

export function StatusBadge({ status }: { status: UserStatus }) {
  const { statusLabel } = useI18n()
  return (
    <span className={`status status-${status}`}>
      <span className="status-dot" aria-hidden="true" />
      {statusLabel(status)}
    </span>
  )
}

export function Card({ className, children }: { className?: string; children: ReactNode }) {
  return <section className={cn('card', className)}>{children}</section>
}

export function Spinner({ size = 16 }: { size?: number }) {
  return <span className="spinner" style={{ width: size, height: size }} aria-hidden="true" />
}

export function EmptyState({
  title,
  description,
  action,
}: {
  title: string
  description: string
  action?: ReactNode
}) {
  return (
    <div className="empty-state">
      <div className="empty-mark" aria-hidden="true">
        <AlertIcon size={18} />
      </div>
      <p className="empty-title">{title}</p>
      <p className="empty-description">{description}</p>
      {action}
    </div>
  )
}

function useDismiss(open: boolean, onClose: () => void) {
  useEffect(() => {
    if (!open) return
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose()
    }
    document.addEventListener('keydown', onKey)
    const previous = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    return () => {
      document.removeEventListener('keydown', onKey)
      document.body.style.overflow = previous
    }
  }, [open, onClose])
}

interface OverlayProps {
  open: boolean
  onClose: () => void
  title: string
  description?: string
  children: ReactNode
  footer?: ReactNode
  /** A drawer for work rather than for a form: wide enough to read a table in. */
  wide?: boolean
}

// Dialog widths are a scale rather than a number per dialog: what a dialog says it is, not what
// it measured. `sm` is a confirmation, `md` a form, `lg` something you read a while, `xl`
// something you scan across. The height it may grow to comes with the size (see `.modal` in
// styles.css); a dialog that needs more than `xl` is a different surface, not a bigger dialog.
export type ModalSize = 'sm' | 'md' | 'lg' | 'xl'

export function Modal({
  open,
  onClose,
  title,
  description,
  children,
  footer,
  size = 'md',
}: OverlayProps & { size?: ModalSize }) {
  const { t } = useI18n()
  useDismiss(open, onClose)
  if (!open) return null
  return (
    <div className="overlay" role="presentation" onMouseDown={onClose}>
      <div
        className="modal"
        data-size={size}
        role="dialog"
        aria-modal="true"
        aria-label={title}
        onMouseDown={(event) => event.stopPropagation()}
      >
        <header className="modal-header">
          <div>
            <h2 className="modal-title">{title}</h2>
            {description ? <p className="modal-description">{description}</p> : null}
          </div>
          <IconButton label={t('common.close')} onClick={onClose}>
            <CloseIcon size={15} />
          </IconButton>
        </header>
        <div className="modal-body">{children}</div>
        {footer ? <footer className="modal-footer">{footer}</footer> : null}
      </div>
    </div>
  )
}

export function Drawer({ open, onClose, title, description, children, footer, wide }: OverlayProps) {
  const { t } = useI18n()
  useDismiss(open, onClose)
  if (!open) return null
  return (
    <div className="overlay overlay-side" role="presentation" onMouseDown={onClose}>
      <aside
        className={wide ? 'drawer drawer-wide' : 'drawer'}
        role="dialog"
        aria-modal="true"
        aria-label={title}
        onMouseDown={(event) => event.stopPropagation()}
      >
        <header className="drawer-header">
          <div>
            <h2 className="drawer-title">{title}</h2>
            {description ? <p className="drawer-description">{description}</p> : null}
          </div>
          <IconButton label={t('common.close')} onClick={onClose}>
            <CloseIcon size={15} />
          </IconButton>
        </header>
        <div className="drawer-body">{children}</div>
        {footer ? <footer className="drawer-footer">{footer}</footer> : null}
      </aside>
    </div>
  )
}

/** A labelled set of options inside a menu: a setting, not a command. */
export interface MenuSelect {
  label: string
  value: string
  options: { value: string; label: string }[]
  onChange: (value: string) => void
}

export interface MenuItem {
  label: string
  icon?: ReactNode
  tone?: 'default' | 'danger'
  disabled?: boolean
  /** A list of places, one of which you are in: the item says which. */
  checked?: boolean
  onSelect: () => void
}

export function Menu({
  label,
  items,
  selects = [],
  trigger,
  header,
  panelWidth = 184,
  panelClassName,
  side = 'below',
}: {
  label: string
  items: MenuItem[]
  selects?: MenuSelect[]
  trigger?: ReactNode
  header?: ReactNode
  panelWidth?: number
  /** For a menu that belongs to a dense surface: the row it hangs off sets its own scale. */
  panelClassName?: string
  /**
   * Where the panel goes. `below` is the default and right-aligns to the trigger, which is right
   * for a toolbar at the top of a page. `right` puts it beside the trigger, for a trigger at the
   * end of a narrow column: a panel that opens inward covers the very list it belongs to.
   */
  side?: 'below' | 'right'
}) {
  const [open, setOpen] = useState(false)
  const [position, setPosition] = useState({ top: 0, left: 0 })
  const buttonRef = useRef<HTMLButtonElement>(null)
  const menuRef = useRef<HTMLDivElement>(null)
  const menuId = useId()

  // The panel is portaled to <body>: table cells clip overflow, which would
  // otherwise cut the menu off at the row boundary.
  useEffect(() => {
    if (!open) return

    // Placed from the panel's own height, not from a guess: a menu that grows (a setting
    // row, a longer label) has to open upward when the room below it has run out, which is
    // the normal case for a trigger at the bottom of the window.
    const place = () => {
      const rect = buttonRef.current?.getBoundingClientRect()
      if (!rect) return
      const width = menuRef.current?.offsetWidth ?? panelWidth
      const height = menuRef.current?.offsetHeight ?? 160
      if (side === 'right') {
        const left = rect.right + 6
        const flip = left + width > window.innerWidth - 8
        setPosition({
          top: Math.max(8, Math.min(rect.top - 4, window.innerHeight - 8 - height)),
          left: flip ? Math.max(8, rect.left - 6 - width) : left,
        })
        return
      }
      const below = rect.bottom + 4 + height <= window.innerHeight - 8
      setPosition({
        top: below ? rect.bottom + 4 : Math.max(8, rect.top - 4 - height),
        left: Math.max(8, rect.right - width),
      })
    }
    place()

    const onPointerDown = (event: MouseEvent) => {
      const target = event.target as Node
      if (buttonRef.current?.contains(target) || menuRef.current?.contains(target)) return
      setOpen(false)
    }
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOpen(false)
    }

    document.addEventListener('mousedown', onPointerDown)
    document.addEventListener('keydown', onKey)
    window.addEventListener('scroll', place, true)
    window.addEventListener('resize', place)
    return () => {
      document.removeEventListener('mousedown', onPointerDown)
      document.removeEventListener('keydown', onKey)
      window.removeEventListener('scroll', place, true)
      window.removeEventListener('resize', place)
    }
  }, [open, panelWidth, side])

  return (
    <>
      <button
        ref={buttonRef}
        className={cn(trigger ? 'menu-trigger' : 'icon-btn')}
        aria-label={label}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls={menuId}
        onClick={() => setOpen((value) => !value)}
      >
        {trigger ?? (
          <span className="menu-dots" aria-hidden="true">
            <span />
            <span />
            <span />
          </span>
        )}
      </button>
      {open
        ? createPortal(
            <div
              ref={menuRef}
              className={cn('menu-panel menu-panel-floating', panelClassName)}
              role="menu"
              id={menuId}
              style={{ top: position.top, left: position.left }}
            >
              {header ? <div className="menu-panel-header">{header}</div> : null}
              {selects.map((select) => (
                <div className="menu-select" key={select.label}>
                  <span className="menu-select-label">{select.label}</span>
                  <div className="menu-select-options" role="group" aria-label={select.label}>
                    {select.options.map((option) => (
                      <button
                        key={option.value}
                        type="button"
                        className="menu-select-option"
                        aria-pressed={option.value === select.value}
                        onClick={() => select.onChange(option.value)}
                      >
                        {option.label}
                      </button>
                    ))}
                  </div>
                </div>
              ))}
              {items.map((item) => (
                <button
                  key={item.label}
                  role={item.checked === undefined ? 'menuitem' : 'menuitemradio'}
                  aria-checked={item.checked}
                  className={cn(
                    'menu-item',
                    item.tone === 'danger' && 'menu-item-danger',
                    item.checked && 'menu-item-checked',
                  )}
                  disabled={item.disabled}
                  onClick={() => {
                    setOpen(false)
                    item.onSelect()
                  }}
                >
                  {item.icon}
                  {item.label}
                  {item.checked ? (
                    <span className="menu-item-check" aria-hidden="true">
                      <CheckIcon size={12} />
                    </span>
                  ) : null}
                </button>
              ))}
            </div>,
            document.body,
          )
        : null}
    </>
  )
}

export function TableSkeleton({ rows = 8, columns = 6 }: { rows?: number; columns?: number }) {
  return (
    <div className="skeleton-table" aria-hidden="true">
      {Array.from({ length: rows }).map((_, rowIndex) => (
        <div className="skeleton-row" key={rowIndex}>
          {Array.from({ length: columns }).map((__, columnIndex) => (
            <span
              key={columnIndex}
              className="skeleton-bar"
              style={{ width: columnIndex === 0 ? '18%' : `${8 + ((rowIndex + columnIndex) % 4) * 3}%` }}
            />
          ))}
        </div>
      ))}
    </div>
  )
}

export function Pagination({
  page,
  pageSize,
  total,
  onPageChange,
  note,
}: {
  page: number
  pageSize: number
  total: number
  onPageChange: (page: number) => void
  /** Said beside the count rather than under the list: it is about the same thing the count is. */
  note?: ReactNode
}) {
  const pageCount = Math.max(1, Math.ceil(total / pageSize))
  const from = total === 0 ? 0 : (page - 1) * pageSize + 1
  const to = Math.min(total, page * pageSize)
  const { t } = useI18n()

  return (
    <div className="pagination">
      <p className="pagination-label">{t('pagination.label', { from, to, total })}</p>
      {note ? <span className="pagination-note">{note}</span> : null}
      <div className="pagination-controls">
        <button
          className="icon-btn"
          aria-label={t('pagination.previous')}
          disabled={page <= 1}
          onClick={() => onPageChange(page - 1)}
        >
          <ChevronLeftIcon size={15} />
        </button>
        <span className="pagination-page">
          {page} / {pageCount}
        </span>
        <button
          className="icon-btn"
          aria-label={t('pagination.next')}
          disabled={page >= pageCount}
          onClick={() => onPageChange(page + 1)}
        >
          <ChevronRightIcon size={15} />
        </button>
      </div>
    </div>
  )
}

export function Tabs<T extends string>({
  value,
  onChange,
  items,
  label,
}: {
  value: T
  onChange: (next: T) => void
  items: { value: T; label: string }[]
  label: string
}) {
  return (
    <div className="tabs" role="tablist" aria-label={label}>
      {items.map((item) => (
        <button
          key={item.value}
          type="button"
          role="tab"
          aria-selected={value === item.value}
          className={cn('tab', value === item.value && 'tab-active')}
          onClick={() => onChange(item.value)}
        >
          {item.label}
        </button>
      ))}
    </div>
  )
}

export function Toggle({
  checked,
  onChange,
  label,
  disabled = false,
}: {
  checked: boolean
  onChange: (value: boolean) => void
  label: string
  disabled?: boolean
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      className={cn('toggle', checked && 'toggle-on')}
      disabled={disabled}
      onClick={() => onChange(!checked)}
    />
  )
}
