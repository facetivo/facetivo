import {
  cloneElement,
  createContext,
  isValidElement,
  useCallback,
  useContext,
  useEffect,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from 'react'
import { createPortal } from 'react-dom'
import { useIconHint } from './IconHints'
import type {
  ButtonHTMLAttributes,
  CSSProperties,
  InputHTMLAttributes,
  KeyboardEvent as ReactKeyboardEvent,
  MouseEvent as ReactMouseEvent,
  ReactElement,
  ReactNode,
  Ref,
  RefObject,
  SelectHTMLAttributes,
  TextareaHTMLAttributes,
} from 'react'
import { avatarTone, initials } from '../lib/format'
import { useI18n } from '../i18n'
import { AlertIcon, CheckIcon, ChevronDownIcon, ChevronLeftIcon, ChevronRightIcon, CloseIcon, InfoIcon, TrashIcon } from './icons'
import type { UserStatus } from '../types'
import { fieldControls, validationEvent } from '../lib/validation'

export function cn(...values: Array<string | false | null | undefined>): string {
  return values.filter(Boolean).join(' ')
}

type ButtonVariant = 'primary' | 'secondary' | 'ghost' | 'danger'

interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  ref?: Ref<HTMLButtonElement>
  variant?: ButtonVariant
  size?: 'sm' | 'md'
  loading?: boolean
  icon?: ReactNode
  /** Accessible label for a square button whose visible content is an icon. */
  iconLabel?: string
}

export function Button({
  variant = 'secondary',
  size = 'md',
  loading = false,
  icon,
  iconLabel,
  className,
  children,
  disabled,
  ...rest
}: ButtonProps) {
  return (
    <button
      className={cn('btn', `btn-${variant}`, size === 'sm' && 'btn-sm', iconLabel && 'btn-icon', className)}
      disabled={disabled || loading}
      aria-busy={loading || undefined}
      aria-label={iconLabel}
      title={iconLabel}
      {...rest}
    >
      {loading ? <span className="spinner" aria-hidden="true" /> : icon}
      {children}
    </button>
  )
}

export function IconButton({
  label,
  hint,
  loading,
  disabled,
  className,
  children,
  ...rest
}: ButtonHTMLAttributes<HTMLButtonElement> & { label: string; hint?: string; loading?: boolean; ref?: Ref<HTMLButtonElement> }) {
  const tooltip = useIconHint(label, hint)
  return (
    <button className={cn('icon-btn', className)} aria-label={label} disabled={disabled || loading}
      aria-busy={loading || undefined} {...tooltip} {...rest}>
      {loading ? <Spinner size={16} /> : children}
    </button>
  )
}

/* Opens a confirmation. The final destructive action keeps its explicit text label. */
export function DeleteTrigger({ label, ...props }: Pick<ButtonHTMLAttributes<HTMLButtonElement>, 'disabled' | 'onClick'> & {
  label?: string
}) {
  const { t } = useI18n()
  return <IconButton type="button" className="delete-trigger" label={label ?? t('common.delete')}
    hint={t('common.delete')} aria-haspopup="dialog" {...props}>
    <TrashIcon size={16} />
  </IconButton>
}

export function InfoTip({ label, children, descriptionId }: {
  label?: string
  children: string
  descriptionId?: string
}) {
  const { t } = useI18n()
  const name = label ? t('common.helpFor', { label }) : t('common.help')
  const id = useId()
  const button = useRef<HTMLButtonElement>(null)
  const panel = useRef<HTMLDivElement>(null)
  const [open, setOpen] = useState(false)
  const [position, setPosition] = useState<CSSProperties>()
  useLayer({ open, rootRef: panel, onClose: () => setOpen(false), restoreFocus: false })

  useLayoutEffect(() => {
    if (!open || !button.current || !panel.current) return
    const anchor = button.current.getBoundingClientRect()
    const { width, height } = panel.current.getBoundingClientRect()
    const inset = 8
    const gap = 4
    const below = window.innerHeight - anchor.bottom - inset - gap
    const above = anchor.top - inset - gap
    const placeAbove = below < height && above > below
    setPosition({
      left: Math.max(inset, Math.min(anchor.left, window.innerWidth - width - inset)),
      maxHeight: Math.max(0, placeAbove ? above : below),
      ...(placeAbove ? { bottom: window.innerHeight - anchor.top + gap } : { top: anchor.bottom + gap }),
    })

    const dismiss = () => setOpen(false)
    const onPointerDown = (event: PointerEvent) => {
      const target = event.target as Node
      if (!panel.current?.contains(target) && !button.current?.contains(target)) dismiss()
    }
    const onFocusIn = (event: FocusEvent) => {
      const target = event.target as Node
      if (!panel.current?.contains(target) && !button.current?.contains(target)) dismiss()
    }
    const onScroll = (event: Event) => {
      if (!panel.current?.contains(event.target as Node)) dismiss()
    }
    document.addEventListener('pointerdown', onPointerDown, true)
    document.addEventListener('focusin', onFocusIn)
    window.addEventListener('scroll', onScroll, true)
    window.addEventListener('resize', dismiss)
    return () => {
      document.removeEventListener('pointerdown', onPointerDown, true)
      document.removeEventListener('focusin', onFocusIn)
      window.removeEventListener('scroll', onScroll, true)
      window.removeEventListener('resize', dismiss)
    }
  }, [open, children])

  return <>
    {descriptionId ? <span id={descriptionId} hidden>{children}</span> : null}
    <IconButton ref={button} type="button" className="info-tip-trigger" label={name} data-secondary-focus
      aria-expanded={open} aria-controls={open ? id : undefined} aria-describedby={open ? id : undefined}
      onClick={() => setOpen(!open)}>
      <InfoIcon size={15} />
    </IconButton>
    {open ? createPortal(
      <div ref={panel} id={id} className="info-tip-panel" style={position}>{children}</div>,
      document.body,
    ) : null}
  </>
}

interface FieldProps {
  label: ReactNode
  hideLabel?: boolean
  htmlFor?: string
  hint?: string
  help?: string
  error?: string
  /** A local constraint evaluated from the current values, including related fields. */
  validation?: string
  /** Use for composite inputs without a native required attribute. */
  required?: boolean
  children: ReactNode
}

interface FieldContextValue {
  htmlFor?: string
  labelId: string
  descriptionId?: string
  invalid: boolean
  required?: boolean
  register: (id: string) => () => void
  touch: () => void
}

const FieldContext = createContext<FieldContextValue | null>(null)

export function Field({ label, hideLabel, htmlFor, hint, help, error, validation, required, children }: FieldProps) {
  const { t } = useI18n()
  const id = useId()
  const root = useRef<HTMLDivElement>(null)
  const [interacted, setInteracted] = useState(false)
  // Keep the constraint translatable when the interface language changes mid-edit.
  const [nativeError, setNativeError] = useState<Parameters<typeof t>>()
  const check = useCallback((): Parameters<typeof t> | undefined => {
    if (!root.current) return undefined
    for (const control of fieldControls(root.current)) {
      if (!('validity' in control) || !('willValidate' in control) || !control.willValidate) continue
      const input = control as HTMLInputElement
      const state = input.validity
      if (state.badInput) return ['validation.format']
      if (state.valueMissing || (input.required && input.type !== 'password' && !input.value.trim())) return ['validation.required']
      if (state.typeMismatch && input.type === 'email') return ['drawer.emailInvalid']
      if (state.typeMismatch && input.type === 'url') return ['validation.url']
      if (state.patternMismatch) return ['validation.format']
      if (input.value && input.minLength > 0 && input.value.length < input.minLength) return ['validation.minLength', { count: input.minLength }]
      if (state.rangeUnderflow) return ['validation.minimum', { value: input.min }]
      if (state.rangeOverflow) return ['validation.maximum', { value: input.max }]
      if (state.stepMismatch) return ['validation.step']
    }
    return undefined
  }, [])
  const reveal = useCallback(() => {
    const issue = check()
    setInteracted(true)
    setNativeError(issue)
    return issue || validation
  }, [check, validation])
  useLayoutEffect(() => {
    const element = root.current
    if (!element) return
    const validate = (event: Event) => { if (reveal()) event.preventDefault() }
    element.addEventListener(validationEvent, validate)
    return () => element.removeEventListener(validationEvent, validate)
  }, [reveal])
  const edited = (event: React.SyntheticEvent<HTMLDivElement>) => {
    if (!(event.target instanceof HTMLElement) || !fieldControls(event.currentTarget).includes(event.target)) return
    reveal()
    if (event.type === 'invalid') {
      event.preventDefault()
      const input = event.target as HTMLInputElement
      if (input.form?.querySelector('input:invalid, textarea:invalid, select:invalid') === input) input.focus()
    }
  }
  const feedback = (interacted ? validation || (nativeError && t(...nativeError)) : undefined) || error
  const [controls, setControls] = useState<string[]>([])
  const register = useCallback((controlId: string) => {
    setControls((current) => [...current, controlId])
    return () => setControls((current) => current.filter((one) => one !== controlId))
  }, [])
  const context = useMemo(() => ({
    htmlFor,
    labelId: `${id}-label`,
    descriptionId: cn((feedback || hint) && `${id}-description`, help && `${id}-help`) || undefined,
    invalid: Boolean(feedback),
    required,
    register,
    touch: reveal,
  }), [htmlFor, id, feedback, hint, help, register, reveal, required])
  const fieldLabel = <label id={context.labelId} className="field-label" hidden={hideLabel} htmlFor={htmlFor ?? controls[0]}>{label}</label>
  return (
    <FieldContext.Provider value={context}>
      <div ref={root} className="field" role="group" data-validation-field="" data-required={required || undefined}
        onChange={edited} onBlur={edited} onInvalid={edited}>
        {hideLabel && !help ? fieldLabel : <div className="heading-with-info">
          {fieldLabel}
          {hideLabel ? null : <span className="field-required-mark" aria-hidden="true">*</span>}
          {help ? <InfoTip label={typeof label === 'string' ? label : undefined} descriptionId={`${id}-help`}>{help}</InfoTip> : null}
        </div>}
        {children}
        {feedback ? (
          <p id={`${id}-description`} className="field-error" aria-live="polite">
            <AlertIcon size={13} />
            {feedback}
          </p>
        ) : hint ? (
          <p id={`${id}-description`} className="field-hint">{hint}</p>
        ) : null}
      </div>
    </FieldContext.Provider>
  )
}

export function useFieldInteraction() {
  return useContext(FieldContext)?.touch
}

type FieldControlProps = Pick<InputHTMLAttributes<HTMLInputElement>,
  'id' | 'aria-label' | 'aria-labelledby' | 'aria-describedby' | 'aria-invalid'> & { invalid?: boolean }

export function useFieldControl(props: FieldControlProps) {
  const generatedId = useId()
  const field = useContext(FieldContext)
  const id = props.id ?? field?.htmlFor ?? generatedId
  const register = field?.register
  useLayoutEffect(() => register?.(id), [register, id])
  const invalid = Boolean(props.invalid || field?.invalid ||
    props['aria-invalid'] === true || props['aria-invalid'] === 'true')
  return {
    id,
    'aria-labelledby': props['aria-labelledby'] ?? (props['aria-label'] ? undefined : field?.labelId),
    'aria-describedby': cn(props['aria-describedby'], field?.descriptionId) || undefined,
    'aria-invalid': invalid || props['aria-invalid'],
    'aria-required': field?.required || undefined,
  }
}

interface InputProps extends InputHTMLAttributes<HTMLInputElement> {
  invalid?: boolean
  ref?: Ref<HTMLInputElement>
}

export function Input({ invalid, className, ...rest }: InputProps) {
  const field = useFieldControl({ ...rest, invalid })
  return <input {...rest} {...field} className={cn('input', field['aria-invalid'] === true && 'input-invalid', className)} />
}

interface TextareaProps extends TextareaHTMLAttributes<HTMLTextAreaElement> {
  invalid?: boolean
  ref?: Ref<HTMLTextAreaElement>
}

export function Textarea({ invalid, className, ...rest }: TextareaProps) {
  const field = useFieldControl({ ...rest, invalid })
  return <textarea {...rest} {...field} className={cn('textarea', field['aria-invalid'] === true && 'input-invalid', className)} />
}

interface SelectProps extends SelectHTMLAttributes<HTMLSelectElement> {
  invalid?: boolean
  ref?: Ref<HTMLSelectElement>
}

export function Select({ invalid, className, children, ...rest }: SelectProps) {
  const field = useFieldControl({ ...rest, invalid })
  return (
    <div className={cn('select-wrap', field['aria-invalid'] === true && 'input-invalid')}>
      <select {...rest} {...field} className={cn('select', className)}>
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
  value: string | undefined
  onChange: (value: string) => void
  /** An empty string may be a real option. Only undefined means no selection. */
  clear?: { label: string; onClick: () => void }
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
  'aria-labelledby'?: string
  'aria-describedby'?: string
  'aria-invalid'?: InputHTMLAttributes<HTMLInputElement>['aria-invalid']
  className?: string
}

export function comboboxPosition(box: DOMRect, minWidth = 180) {
  const width = Math.min(Math.max(box.width, minWidth), window.innerWidth - 16)
  const left = Math.max(8, Math.min(box.left, window.innerWidth - width - 8))
  const below = window.innerHeight - box.bottom
  const above = below < 220 && box.top > below
  const available = (above ? box.top : below) - 12
  return {
    left, width,
    top: above ? undefined : box.bottom + 4,
    bottom: above ? window.innerHeight - box.top + 4 : undefined,
    maxHeight: `min(18rem, ${Math.max(0, available)}px)`,
  }
}

// A list long enough to scroll is a list nobody finds a name in by scrolling. This is the select for
// those: the same button, and a panel with a filter line and the keyboard. The panel is drawn in a
// portal against the button's own rectangle, because the place these live — a dialog body that
// scrolls, a table cell — would clip it otherwise.
export function Combobox({
  value,
  onChange,
  clear,
  options,
  id,
  invalid,
  disabled,
  placeholder,
  className,
  editable = false,
  'aria-label': ariaLabel,
  'aria-labelledby': ariaLabelledBy,
  'aria-describedby': ariaDescribedBy,
  'aria-invalid': ariaInvalid,
}: ComboboxProps) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [cursor, setCursor] = useState(0)
  const [at, setAt] = useState<CSSProperties>({})
  const listId = useId()
  const buttonRef = useRef<HTMLButtonElement>(null)
  // Whichever control is on screen is what the panel hangs from.
  const typedRef = useRef<HTMLInputElement>(null)
  const panelRef = useRef<HTMLDivElement>(null)
  const inputRef = useRef<HTMLInputElement>(null)
  const field = useFieldControl({ id, invalid, 'aria-label': ariaLabel,
    'aria-labelledby': ariaLabelledBy, 'aria-describedby': ariaDescribedBy, 'aria-invalid': ariaInvalid })
  useLayer({ open, rootRef: panelRef, onClose: () => setOpen(false), restoreFocusRef: editable ? typedRef : buttonRef })

  const chosen = options.find((option) => option.value === value)
  const asked = query.trim().toLowerCase()
  const shown = asked
    ? options.filter((option) =>
        `${option.label} ${option.keywords ?? ''} ${option.value}`.toLowerCase().includes(asked))
    : options
  const activeIndex = shown[cursor] && !shown[cursor].disabled ? cursor : shown.findIndex((option) => !option.disabled)
  const activeOption = useRef<HTMLButtonElement>(null)

  // Focus stays in the search field. Scroll only the list, leaving the panel anchor in place.
  useLayoutEffect(() => {
    const option = activeOption.current
    const list = option?.parentElement
    if (!option || !list || list.scrollHeight <= list.clientHeight) return
    const row = option.getBoundingClientRect()
    const bounds = list.getBoundingClientRect()
    if (row.top < bounds.top) list.scrollTop += row.top - bounds.top
    else if (row.bottom > bounds.bottom) list.scrollTop += row.bottom - bounds.bottom
  }, [open, activeIndex, query])

  // Opening measures the button: the panel is fixed, so where it goes has to be decided at the
  // moment it is put there rather than by the layout it is leaving.
  const openPanel = () => {
    const box = (editable ? typedRef.current : buttonRef.current)?.getBoundingClientRect()
    if (!box) return
    setAt(comboboxPosition(box))
    // Only a real choice becomes the text: the "any" option is a label, not a value somebody typed.
    const initial = editable && value ? (chosen?.label ?? '') : ''
    setQuery(initial)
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
    const control = editable ? typedRef.current : buttonRef.current
    const anchor = control?.getBoundingClientRect()
    inputRef.current?.focus({ preventScroll: true })
    // A panel anchored to a rectangle is wrong the moment that rectangle moves, and closing is
    // better than a list floating over what it no longer belongs to. The list's own scrolling is
    // not that: it is the one place inside the panel where things move.
    const onMove = (event: Event) => {
      if (event.target instanceof Node && panelRef.current?.contains(event.target)) return
      if (event.type === 'scroll' && control && anchor) {
        const next = control.getBoundingClientRect()
        // A queued scroll event may arrive after the picker was already positioned.
        if (next.left === anchor.left && next.top === anchor.top && next.width === anchor.width && next.height === anchor.height) return
      }
      close()
    }
    const onDown = (event: MouseEvent) => {
      const target = event.target as Node
      if (panelRef.current?.contains(target) || control?.contains(target)) return
      close()
    }
    const onTransitionEnd = (event: TransitionEvent) => {
      if (control && event.target instanceof HTMLElement && event.target.contains(control)) {
        setAt(comboboxPosition(control.getBoundingClientRect()))
      }
    }
    document.addEventListener('transitionend', onTransitionEnd)
    window.addEventListener('resize', onMove)
    window.addEventListener('scroll', onMove, true)
    document.addEventListener('mousedown', onDown)
    return () => {
      document.removeEventListener('transitionend', onTransitionEnd)
      window.removeEventListener('resize', onMove)
      window.removeEventListener('scroll', onMove, true)
      document.removeEventListener('mousedown', onDown)
    }
  }, [open, editable])

  const step = (by: 1 | -1) => {
    if (shown.length === 0) return
    let next = activeIndex
    for (let moved = 0; moved < shown.length; moved++) {
      next = (next + by + shown.length) % shown.length
      if (!shown[next].disabled) break
    }
    setCursor(next)
  }

  const onKeyDown = (event: ReactKeyboardEvent<HTMLInputElement | HTMLButtonElement>) => {
    if (!open) {
      if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
        event.preventDefault()
        openPanel()
      }
      return
    }
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault()
      step(event.key === 'ArrowDown' ? 1 : -1)
    } else if (event.key === 'Home' || event.key === 'End') {
      event.preventDefault()
      const enabled = shown.map((option, index) => option.disabled ? -1 : index).filter((index) => index >= 0)
      setCursor((event.key === 'Home' ? enabled[0] : enabled.at(-1)) ?? 0)
    } else if (event.key === 'Enter') {
      event.preventDefault()
      const option = shown[activeIndex]
      if (option) pick(option)
    } else if (event.key === 'Escape' || event.key === 'Tab') {
      if (event.key === 'Escape') {
        event.preventDefault()
        event.stopPropagation()
      }
      close()
      ;(editable ? typedRef.current : buttonRef.current)?.focus()
    }
  }

  return (
    <div className={cn('combo', field['aria-invalid'] === true && 'input-invalid', className)}>
      {editable ? (
        <input
          ref={typedRef}
          {...field}
          type="text"
          className="combo-btn combo-typed"
          disabled={disabled}
          value={open ? query : (chosen?.label ?? '')}
          placeholder={placeholder ?? ''}
          role="combobox"
          aria-expanded={open}
          aria-controls={open ? listId : undefined}
          aria-activedescendant={open && activeIndex >= 0 ? `${listId}-${activeIndex}` : undefined}
          aria-autocomplete="list"
          aria-label={ariaLabel}
          onChange={(event) => {
            if (!open) setOpen(true)
            setQuery(event.target.value)
            setCursor(0)
            // The panel follows a value typed into a closed control: it has to be measured again.
            const box = typedRef.current?.getBoundingClientRect()
            if (box && !open) setAt(comboboxPosition(box))
          }}
          onClick={() => { if (!open) openPanel() }}
          onKeyDown={onKeyDown}
        />
      ) : (
        <button
          ref={buttonRef}
          {...field}
          type="button"
          role="combobox"
          aria-controls={open ? listId : undefined}
          aria-activedescendant={open && activeIndex >= 0 ? `${listId}-${activeIndex}` : undefined}
          onKeyDown={onKeyDown}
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
      {clear && value !== undefined ? (
        <IconButton type="button" className="combo-clear" label={clear.label} disabled={disabled} onClick={() => {
          close()
          ;(editable ? typedRef.current : buttonRef.current)?.focus({ preventScroll: true })
          clear.onClick()
        }}>
          <CloseIcon size={14} />
        </IconButton>
      ) : null}
      {open
        ? createPortal(
            <div
              ref={panelRef}
              className="combo-panel"
              style={at}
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
                aria-activedescendant={activeIndex >= 0 ? `${listId}-${activeIndex}` : undefined}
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
                      ref={index === activeIndex ? activeOption : undefined}
                      id={`${listId}-${index}`}
                      type="button"
                      tabIndex={-1}
                      role="option"
                      onMouseDown={(event) => event.preventDefault()}
                      aria-selected={option.value === value}
                      disabled={option.disabled}
                      className={cn('combo-option', index === activeIndex && 'combo-option-active',
                        option.value === value && 'combo-option-chosen')}
                      onMouseMove={() => setCursor(index)}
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

export function SessionLoading() {
  const { t } = useI18n()
  return <main className="boot-screen">
    <p role="status"><Spinner />{t('auth.checkingSession')}</p>
  </main>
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

const OverlayContext = createContext<string | undefined>(undefined)
const DialogSurfaceContext = createContext<RefObject<HTMLElement | null> | null>(null)

interface Layer {
  id: string
  parentId?: string
  root: HTMLElement
  dialog?: HTMLElement
  dismiss: () => void
  restoreFocus: HTMLElement | null
}

const layers: Layer[] = []
const inertElements = new Map<HTMLElement, boolean>()
let bodyOverflow = ''
let scrollLocks = 0
let backgroundObserver: MutationObserver | undefined

const focusableSelector = 'button, a[href], input, select, textarea, summary, [tabindex], [contenteditable="true"]'

function focusableElements(root: HTMLElement) {
  return Array.from(root.querySelectorAll<HTMLElement>(focusableSelector)).filter((element) => {
    if (element.tabIndex < 0 || element.matches(':disabled, [aria-disabled="true"]') || element.closest('[hidden], [inert]')) return false
    for (let details = element.closest('details:not([open])'); details;
      details = details.parentElement?.closest('details:not([open])') ?? null) {
      if (!details.querySelector(':scope > summary')?.contains(element)) return false
    }
    if (typeof element.checkVisibility === 'function') return element.checkVisibility({ checkVisibilityCSS: true })
    const style = getComputedStyle(element)
    return style.display !== 'none' && style.visibility !== 'hidden'
  })
}

function activeDialog() {
  return [...layers].reverse().find((layer) => layer.dialog)
}

function syncLayers() {
  for (const [element, inert] of inertElements) {
    if (inert) element.setAttribute('inert', '')
    else element.removeAttribute('inert')
  }
  inertElements.clear()
  const dialog = activeDialog()
  if (dialog) {
    const allowed = layers.filter((layer) => layer === dialog || layer.parentId === dialog.id).map((layer) => layer.root)
    const protect = (element: HTMLElement) => {
      if (allowed.includes(element)) return
      if (allowed.some((root) => element.contains(root))) {
        for (const child of element.children) if (child instanceof HTMLElement) protect(child)
      } else {
        inertElements.set(element, element.hasAttribute('inert'))
        element.setAttribute('inert', '')
      }
    }
    for (const child of document.body.children) if (child instanceof HTMLElement) protect(child)
  }
  layers.forEach((layer, index) => {
    layer.root.style.zIndex = `calc(var(--z-overlay) + ${index + 1})`
  })
}

function onLayerKeyDown(event: KeyboardEvent) {
  if (event.defaultPrevented || event.isComposing) return
  // A customizable native select sends key events from the focused option.
  // Its picker handles Escape and Tab before the enclosing dialog does.
  if (event.target instanceof HTMLOptionElement) return
  const top = layers.at(-1)
  if (event.key === 'Escape' && top) {
    event.preventDefault()
    event.stopImmediatePropagation()
    top.dismiss()
    return
  }
  const layer = activeDialog()
  if (event.key !== 'Tab' || !layer?.dialog) return
  const roots = layers.filter((one) => one === layer || one.parentId === layer.id).map((one) => one.dialog ?? one.root)
  const controls = roots.flatMap(focusableElements)
  const first = controls[0]
  const last = controls.at(-1)
  const active = document.activeElement
  if (!first) {
    event.preventDefault()
    layer.dialog.focus()
  } else if (event.shiftKey ? active === first || !controls.includes(active as HTMLElement)
    : active === last || !controls.includes(active as HTMLElement)) {
    event.preventDefault()
    ;(event.shiftKey ? last : first)?.focus()
  }
}

function onLayerFocus(event: FocusEvent) {
  const layer = activeDialog()
  if (!layer?.dialog) return
  if (layers.some((one) => (one === layer || one.parentId === layer.id) && one.root.contains(event.target as Node))) return
  ;(focusableElements(layer.dialog)[0] ?? layer.dialog).focus()
}

export function useLayer({ open, rootRef, dialogRef, onClose, initialFocusRef, restoreFocusRef, restoreFocus = true }: {
  open: boolean
  rootRef: RefObject<HTMLElement | null>
  dialogRef?: RefObject<HTMLElement | null>
  onClose: () => void
  initialFocusRef?: RefObject<HTMLElement | null>
  restoreFocusRef?: RefObject<HTMLElement | null>
  restoreFocus?: boolean
}) {
  const id = useId()
  const parentId = useContext(OverlayContext)
  const closeRef = useRef(onClose)
  const initialRef = useRef(initialFocusRef)
  const restoreTarget = useRef<HTMLElement | null>(null)
  const wasOpen = useRef(false)
  if (open && !wasOpen.current && typeof document !== 'undefined') {
    restoreTarget.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
  }
  wasOpen.current = open
  closeRef.current = onClose
  initialRef.current = initialFocusRef
  useLayoutEffect(() => {
    if (!open || !rootRef.current) return
    const layer: Layer = {
      id, parentId, root: rootRef.current, dialog: dialogRef?.current ?? undefined,
      dismiss: () => closeRef.current(),
      restoreFocus: restoreFocusRef?.current ?? restoreTarget.current,
    }
    if (!layers.length) {
      document.addEventListener('keydown', onLayerKeyDown)
      document.addEventListener('focusin', onLayerFocus)
    }
    const descendant = layers.findIndex((one) => one.parentId === id)
    layers.splice(descendant < 0 ? layers.length : descendant, 0, layer)
    if (layer.dialog) {
      if (scrollLocks++ === 0) {
        bodyOverflow = document.body.style.overflow
        document.body.style.overflow = 'hidden'
        backgroundObserver = new MutationObserver(syncLayers)
        backgroundObserver.observe(document.body, { childList: true })
      }
    }
    syncLayers()
    if (layer.dialog && activeDialog() === layer) {
      const firstControl = focusableElements(layer.dialog).find((control) => !control.hasAttribute('data-secondary-focus'))
      ;(initialRef.current?.current ?? layer.dialog.querySelector<HTMLElement>('[autofocus], [data-autofocus]') ??
        (layer.dialog.contains(document.activeElement) ? document.activeElement as HTMLElement : null) ??
        firstControl ?? layer.dialog).focus()
    }
    return () => {
      const index = layers.indexOf(layer)
      const wasTop = index === layers.length - 1
      const coveringDialog = restoreFocus && layer.dialog ? layers.slice(index + 1).find((one) => one.dialog) : undefined
      if (coveringDialog && (!coveringDialog.restoreFocus?.isConnected || layer.root.contains(coveringDialog.restoreFocus))) {
        coveringDialog.restoreFocus = layer.restoreFocus
      }
      layers.splice(index, 1)
      if (layer.dialog && --scrollLocks === 0) {
        document.body.style.overflow = bodyOverflow
        backgroundObserver?.disconnect()
        backgroundObserver = undefined
      }
      syncLayers()
      if (!layers.length) {
        document.removeEventListener('keydown', onLayerKeyDown)
        document.removeEventListener('focusin', onLayerFocus)
      }
      if (wasTop && restoreFocus) {
        const remaining = activeDialog()
        if (layer.restoreFocus?.isConnected && !layer.restoreFocus.closest('[inert]') &&
          (!remaining || remaining.root.contains(layer.restoreFocus))) {
          layer.restoreFocus.focus({ preventScroll: true })
        } else if (remaining?.dialog) {
          ;(focusableElements(remaining.dialog)[0] ?? remaining.dialog).focus()
        }
      }
    }
  }, [open, id, parentId, rootRef, dialogRef, restoreFocusRef, restoreFocus])
  return id
}

interface OverlayProps {
  open: boolean
  onClose: () => void
  title: string
  description?: string
  help?: string
  children?: ReactNode
  footer?: ReactNode
  headerActions?: ReactNode
  busy?: boolean
  closeDisabled?: boolean
  onBeforeClose?: () => boolean
  initialFocusRef?: RefObject<HTMLElement | null>
  /** A drawer for work rather than for a form: wide enough to read a table in. */
  wide?: boolean
}

// Sizes describe the usable grid span. The frame adds its own insets outside it.
export type ModalSize = 'sm' | 'md' | 'lg' | 'xl'

export type DrawerSize = 'md' | 'lg'
type DrawerProps = OverlayProps & { insideDialog?: boolean; className?: string }

function OverlaySurface({
  open, onClose, title, description, help, children, footer, wide, busy = false, closeDisabled = false,
  onBeforeClose, initialFocusRef, size, side = false, insideDialog = false, className, headerActions,
}: DrawerProps & { size?: ModalSize; side?: boolean }) {
  const { t } = useI18n()
  const parentSurface = useContext(DialogSurfaceContext)
  const host = insideDialog ? parentSurface?.current : null
  const rootRef = useRef<HTMLDivElement>(null)
  const dialogRef = useRef<HTMLElement>(null)
  const titleId = useId()
  const descriptionId = useId()
  const requestClose = () => {
    if (layers.at(-1)?.id !== layerId || busy || closeDisabled || onBeforeClose?.() === false) return
    onClose()
  }
  const layerId = useLayer({ open, rootRef, dialogRef, onClose: requestClose, initialFocusRef })
  const prefix = side ? 'drawer' : 'modal'
  const Surface = side ? 'aside' : 'div'
  if (!open) return null
  return createPortal(
    <OverlayContext.Provider value={layerId}>
      <div ref={rootRef} className={cn('overlay', side && 'overlay-side', host && 'overlay-in-dialog')} role="presentation"
        onKeyDown={(event) => {
          if (event.key !== 'Escape' || event.defaultPrevented || event.nativeEvent.isComposing) return
          event.preventDefault()
          event.stopPropagation()
          layers.at(-1)?.dismiss()
        }}
        onMouseDown={(event) => {
          event.stopPropagation()
          if (event.target === event.currentTarget) requestClose()
        }}>
        <Surface
          ref={dialogRef as Ref<HTMLDivElement>}
          className={cn(prefix, side && wide && 'drawer-wide', className)}
          data-size={side ? size : size ?? 'md'}
          role="dialog"
          tabIndex={-1}
          aria-modal="true"
          aria-labelledby={titleId}
          aria-describedby={description ? descriptionId : undefined}
          aria-busy={busy || undefined}
          onMouseDown={(event) => event.stopPropagation()}
        >
          <header className={`${prefix}-header`}>
            <div>
              {help ? <div className="heading-with-info">
                <h2 id={titleId} className={`${prefix}-title`}>{title}</h2>
                <InfoTip label={title}>{help}</InfoTip>
              </div> : <h2 id={titleId} className={`${prefix}-title`}>{title}</h2>}
              {description ? <p id={descriptionId} className={`${prefix}-description`}>{description}</p> : null}
            </div>
            {headerActions && <div className={`${prefix}-header-actions`}>{headerActions}</div>}
            <IconButton type="button" label={t('common.close')} onClick={requestClose} disabled={busy || closeDisabled}>
              <CloseIcon size={15} />
            </IconButton>
          </header>
          <DialogSurfaceContext.Provider value={dialogRef}>
            <div className={`${prefix}-body`}>{children}</div>
          </DialogSurfaceContext.Provider>
          {footer ? <footer className={`${prefix}-footer`}>{footer}</footer> : null}
        </Surface>
      </div>
    </OverlayContext.Provider>,
    host ?? document.body,
  )
}

export function Modal(props: OverlayProps & { size?: ModalSize }) {
  return <OverlaySurface {...props} />
}

export function Drawer(props: DrawerProps & { size?: DrawerSize }) {
  return <OverlaySurface {...props} side />
}

/** A labelled set of options inside a menu: a setting, not a command. */
export interface MenuSelect {
  label: string
  value: string
  options: { value: string; label: string }[]
  onChange: (value: string) => void
}

export interface MenuItem {
  id?: string
  label: string
  title?: string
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
  triggerClassName,
  side = 'below',
  align = 'end',
}: {
  label: string
  items: MenuItem[]
  selects?: MenuSelect[]
  trigger?: ReactNode
  triggerClassName?: string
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
  align?: 'start' | 'end'
}) {
  const [open, setOpen] = useState(false)
  const [position, setPosition] = useState({ top: 0, left: 0 })
  const buttonRef = useRef<HTMLButtonElement>(null)
  const menuRef = useRef<HTMLDivElement>(null)
  const menuId = useId()
  const entryFocus = useRef<'first' | 'last'>('first')
  useLayer({ open, rootRef: menuRef, onClose: () => setOpen(false), restoreFocusRef: buttonRef })

  const menuButtons = () => Array.from(menuRef.current?.querySelectorAll<HTMLButtonElement>('button:not(:disabled):not([aria-disabled="true"])') ?? [])
  const onMenuKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    if (event.key === 'Escape') {
      event.preventDefault()
      event.stopPropagation()
      setOpen(false)
      return
    }
    const controls = menuButtons()
    const at = controls.indexOf(document.activeElement as HTMLButtonElement)
    let next: number | undefined
    if (event.key === 'ArrowDown') next = (at + 1) % controls.length
    if (event.key === 'ArrowUp') next = (at - 1 + controls.length) % controls.length
    if (event.key === 'Home') next = 0
    if (event.key === 'End') next = controls.length - 1
    if (next !== undefined) {
      event.preventDefault()
      controls[next]?.focus()
    }
    if (event.key === 'Tab') {
      buttonRef.current?.focus()
      setOpen(false)
    }
  }

  const triggerElement = isValidElement(trigger) && (trigger.type === 'button' || trigger.type === Button || trigger.type === IconButton)
    ? trigger as ReactElement<ButtonHTMLAttributes<HTMLButtonElement> & { ref?: Ref<HTMLButtonElement> }>
    : undefined
  const originalRef = triggerElement?.props.ref
  const composedRef = useCallback((element: HTMLButtonElement | null) => {
    buttonRef.current = element
    const cleanup = typeof originalRef === 'function' ? originalRef(element) : undefined
    if (originalRef && typeof originalRef !== 'function') originalRef.current = element
    return () => {
      buttonRef.current = null
      if (typeof cleanup === 'function') cleanup()
      else if (typeof originalRef === 'function') originalRef(null)
      else if (originalRef) originalRef.current = null
    }
  }, [originalRef])
  const triggerProps = {
    ref: composedRef,
    type: 'button' as const,
    className: cn(trigger ? 'menu-trigger' : 'icon-btn', triggerElement?.props.className, triggerClassName),
    'aria-label': triggerElement?.props['aria-label'] ?? label,
    'aria-haspopup': 'menu' as const,
    'aria-expanded': open,
    'aria-controls': open ? menuId : undefined,
    onClick: (event: ReactMouseEvent<HTMLButtonElement>) => {
      triggerElement?.props.onClick?.(event)
      if (event.defaultPrevented) return
      entryFocus.current = 'first'
      setOpen((value) => !value)
    },
    onKeyDown: (event: ReactKeyboardEvent<HTMLButtonElement>) => {
      triggerElement?.props.onKeyDown?.(event)
      if (event.defaultPrevented || !['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return
      event.preventDefault()
      entryFocus.current = event.key === 'ArrowUp' || event.key === 'End' ? 'last' : 'first'
      if (open) (entryFocus.current === 'last' ? menuButtons().at(-1) : menuButtons()[0])?.focus()
      else setOpen(true)
    },
  }

  // The panel is portaled to <body>: table cells clip overflow, which would
  // otherwise cut the menu off at the row boundary.
  useLayoutEffect(() => {
    if (!open) return

    // Placed from the panel's own height, not from a guess: a menu that grows (a setting
    // row, a longer label) has to open upward when the room below it has run out, which is
    // the normal case for a trigger at the bottom of the window.
    const place = () => {
      const rect = buttonRef.current?.getBoundingClientRect()
      if (!rect) return
      const width = menuRef.current?.offsetWidth ?? panelWidth
      const height = menuRef.current?.offsetHeight ?? 160
      const lastTop = window.innerHeight - 8 - height
      const lastLeft = window.innerWidth - 8 - width
      let preferredTop: number
      let preferredLeft: number
      if (side === 'right') {
        preferredTop = rect.top - 4
        preferredLeft = rect.right + 6 <= lastLeft ? rect.right + 6 : rect.left - 6 - width
      } else {
        preferredTop = rect.bottom + 4 <= lastTop ? rect.bottom + 4 : rect.top - 4 - height
        preferredLeft = align === 'start' ? rect.left : rect.right - width
      }
      const top = Math.max(8, Math.min(preferredTop, lastTop))
      const left = Math.max(8, Math.min(preferredLeft, lastLeft))
      setPosition((previous) => previous.top === top && previous.left === left ? previous : { top, left })
    }
    place()
    ;(entryFocus.current === 'last' ? menuButtons().at(-1) : menuButtons()[0])?.focus()

    const onPointerDown = (event: MouseEvent) => {
      const target = event.target as Node
      if (buttonRef.current?.contains(target) || menuRef.current?.contains(target)) return
      setOpen(false)
    }
    document.addEventListener('mousedown', onPointerDown)
    window.addEventListener('scroll', place, true)
    window.addEventListener('resize', place)
    const observer = typeof ResizeObserver === 'undefined' ? undefined : new ResizeObserver(place)
    if (menuRef.current) observer?.observe(menuRef.current)
    return () => {
      document.removeEventListener('mousedown', onPointerDown)
      window.removeEventListener('scroll', place, true)
      window.removeEventListener('resize', place)
      observer?.disconnect()
    }
  }, [open, panelWidth, side, align])

  return (
    <>
      {triggerElement ? cloneElement(triggerElement, triggerProps) : (
        <button {...triggerProps}>
          {trigger ?? (
            <span className="menu-dots" aria-hidden="true">
              <span />
              <span />
              <span />
            </span>
          )}
        </button>
      )}
      {open
        ? createPortal(
            <div
              ref={menuRef}
              className={cn('menu-panel menu-panel-floating', panelClassName)}
              role="menu"
              aria-label={label}
              id={menuId}
              onKeyDown={onMenuKeyDown}
              style={{ top: position.top, left: position.left, width: panelWidth, maxWidth: 'calc(100vw - 16px)' }}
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
                        role="menuitemradio"
                        tabIndex={-1}
                        aria-checked={option.value === select.value}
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
                  key={item.id ?? item.label}
                  type="button"
                  title={item.title}
                  tabIndex={-1}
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
                  <span className="menu-item-label">{item.label}</span>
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

  const canPaginate = pageCount > 1 || page > 1
  if (!canPaginate && !note) return null

  return (
    <div className="pagination">
      <p className="pagination-label">{t('pagination.label', { from, to, total })}</p>
      {note ? <span className="pagination-note">{note}</span> : null}
      {canPaginate ? <div className="pagination-controls">
        <IconButton
          type="button"
          label={t('pagination.previous')}
          disabled={page <= 1}
          onClick={() => onPageChange(page - 1)}
        >
          <ChevronLeftIcon size={15} />
        </IconButton>
        <span className="pagination-page">
          {page} / {pageCount}
        </span>
        <IconButton
          type="button"
          label={t('pagination.next')}
          disabled={page >= pageCount}
          onClick={() => onPageChange(page + 1)}
        >
          <ChevronRightIcon size={15} />
        </IconButton>
      </div> : null}
    </div>
  )
}

export function Tabs<T extends string>({
  value,
  onChange,
  items,
  label,
  id,
  className,
}: {
  value: T
  onChange: (next: T) => void
  items: { value: T; label: string; detail?: ReactNode }[]
  label: string
  id?: string
  className?: string
}) {
  const tabList = useRef<HTMLDivElement>(null)
  const activeIndex = Math.max(0, items.findIndex((item) => item.value === value))
  const activeLabel = items[activeIndex]?.label
  useLayoutEffect(() => {
    const list = tabList.current
    if (!list?.clientWidth || list.scrollWidth <= list.clientWidth || activeLabel === undefined) return
    if (!['auto', 'scroll'].includes(getComputedStyle(list).overflowX)) return
    const selected = list.querySelectorAll<HTMLButtonElement>('[role="tab"]')[activeIndex]
    const left = list.getBoundingClientRect().left + list.clientLeft
    const right = left + list.clientWidth
    const bounds = selected.getBoundingClientRect()
    if (bounds.left < left) list.scrollLeft += bounds.left - left
    else if (bounds.right > right) list.scrollLeft += bounds.right - right
  }, [activeIndex, activeLabel])
  const move = (event: ReactKeyboardEvent<HTMLButtonElement>, index: number) => {
    let next: number
    switch (event.key) {
      case 'ArrowLeft':
        next = (index - 1 + items.length) % items.length
        break
      case 'ArrowRight':
        next = (index + 1) % items.length
        break
      case 'Home':
        next = 0
        break
      case 'End':
        next = items.length - 1
        break
      default:
        return
    }
    event.preventDefault()
    const buttons = event.currentTarget.parentElement?.querySelectorAll<HTMLButtonElement>('[role="tab"]')
    buttons?.[next]?.focus()
    if (items[next].value !== value) onChange(items[next].value)
  }
  return (
    <div ref={tabList} className={cn('tabs', className)} role="tablist" aria-label={label}>
      {items.map((item, index) => (
        <button
          key={item.value}
          type="button"
          role="tab"
          id={id ? `${id}-tab-${item.value}` : undefined}
          aria-controls={id ? `${id}-panel-${item.value}` : undefined}
          aria-selected={value === item.value}
          tabIndex={index === activeIndex ? 0 : -1}
          className={cn('tab', value === item.value && 'tab-active')}
          onClick={() => {
            if (value !== item.value) onChange(item.value)
          }}
          onKeyDown={(event) => move(event, index)}
        >
          {item.label}
          {item.detail}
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
