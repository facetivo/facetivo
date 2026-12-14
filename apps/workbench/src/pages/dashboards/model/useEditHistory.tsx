import { useCallback, useEffect, useRef, useState, type RefObject, type SetStateAction } from 'react'
import { IconButton } from '@console/components/ui'
import { RedoIcon, UndoIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'

type Snapshot<T> = {
  past: T[]
  value: T
  future: T[]
  group?: string
  time?: number
}

/** Only the current value is part of a draft. History belongs to a single open editor. */
export function useEditHistory<T extends object | null>(initial: T) {
  const [history, setHistory] = useState<Snapshot<T>>({ past: [], value: initial, future: [] })
  const reset = useCallback((value: T) => setHistory({ past: [], value, future: [] }), [])
  const edit = useCallback((update: SetStateAction<T>, group?: string) => {
    const time = Date.now()
    setHistory((current) => {
      const value = typeof update === 'function' ? update(current.value) : update
      if (value === current.value || JSON.stringify(value) === JSON.stringify(current.value)) return current
      const typing = group && group === current.group && time - (current.time ?? 0) < 700
      return { past: typing ? current.past : [...current.past.slice(-39), current.value], value, future: [], group, time }
    })
  }, [])
  const { past, value, future } = history
  const undo = useCallback(() => {
    if (!past.length) return
    const previous = past[past.length - 1]
    setHistory({ past: past.slice(0, -1), value: previous, future: [value, ...future] })
    return previous
  }, [past, value, future])
  const redo = useCallback(() => {
    if (!future.length) return
    setHistory({ past: [...past, value], value: future[0], future: future.slice(1) })
    return future[0]
  }, [past, value, future])
  return { value, edit, reset, undo, redo, canUndo: past.length > 0, canRedo: future.length > 0 }
}

export function EditHistoryButtons<T extends object | null>({ history, root, disabled, onRestore }: {
  history: ReturnType<typeof useEditHistory<T>>
  root: RefObject<HTMLElement | null>
  disabled?: boolean
  onRestore?: (target: NonNullable<T>) => void
}) {
  const { t } = useI18n()
  const controls = useRef<HTMLDivElement>(null)
  const { canUndo, canRedo, undo, redo } = history
  const restore = useCallback((forward: boolean) => {
    const next = forward ? redo() : undo()
    if (next) onRestore?.(next)
  }, [undo, redo, onRestore])
  useEffect(() => {
    if (disabled) return
    const shortcut = (event: KeyboardEvent) => {
      const target = event.target
      if (event.defaultPrevented || event.isComposing || !(event.metaKey || event.ctrlKey) || event.altKey ||
        !(target instanceof HTMLElement) || !root.current || !controls.current ||
        (target !== document.body && !root.current.contains(target) && !controls.current.contains(target)) ||
        target.isContentEditable || target.closest('input, textarea, select, [role="textbox"], [role="dialog"], [role="menu"]')) return
      const key = event.key.toLowerCase()
      const forward = key === 'y' || (key === 'z' && event.shiftKey)
      if (forward ? !canRedo : key !== 'z' || !canUndo) return
      event.preventDefault()
      restore(forward)
    }
    document.addEventListener('keydown', shortcut)
    return () => document.removeEventListener('keydown', shortcut)
  }, [root, canUndo, canRedo, restore, disabled])

  return <div className="wb-edit-history" ref={controls}>
    <IconButton type="button" label={t('dashboards.undo')} disabled={disabled || !canUndo} onClick={() => restore(false)}
      aria-keyshortcuts="Control+Z Meta+Z" title={t('dashboards.undo') + ' (Ctrl/⌘ Z)'}><UndoIcon /></IconButton>
    <IconButton type="button" label={t('dashboards.redo')} disabled={disabled || !canRedo} onClick={() => restore(true)}
      aria-keyshortcuts="Control+Shift+Z Meta+Shift+Z Control+Y" title={t('dashboards.redo') + ' (Ctrl/⌘ Shift Z)'}><RedoIcon /></IconButton>
  </div>
}
