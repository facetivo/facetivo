import { lazy, Suspense, useId, useRef, useState } from 'react'
import { useFieldControl, useFieldInteraction } from '../ui'
import type { CodeEditorProps } from './CodeEditor'

const CodeEditor = lazy(() => import('./CodeEditor'))

type CodeFieldProps = Omit<CodeEditorProps, 'id'> & {
  id?: string
  height?: string
  resize?: { label: string; initialHeight: number; minHeight: number; maxHeight: number }
}

export function CodeField({ id, height = '9rem', resize, ...props }: CodeFieldProps) {
  const { label, value, onChange, readOnly, placeholder } = props
  const viewportId = useId()
  const [resizedHeight, setResizedHeight] = useState<number>()
  const drag = useRef<{ pointer: number; y: number; height: number } | null>(null)
  const touch = useFieldInteraction()
  const change = (next: string) => {
    onChange(next)
    touch?.()
  }
  const field = useFieldControl({
    id,
    'aria-label': label,
    'aria-describedby': props.descriptionId,
    'aria-invalid': props.invalid,
  })
  const editor = (
    <Suspense fallback={<textarea {...field} aria-label={label} value={value} readOnly={readOnly}
      placeholder={placeholder} spellCheck={false} onChange={(event) => change(event.target.value)} />}>
      <CodeEditor {...props} onChange={change} id={field.id} descriptionId={field['aria-describedby']}
        required={props.required || field['aria-required']} invalid={field['aria-invalid'] === true} />
    </Suspense>
  )
  if (!resize) {
    return <div className="code-field" data-invalid={field['aria-invalid'] || undefined} style={{ height }}>{editor}</div>
  }

  const currentHeight = resizedHeight ?? resize.initialHeight
  const setHeight = (next: number) => setResizedHeight(Math.max(resize.minHeight, Math.min(resize.maxHeight, next)))
  return <div className="code-field" data-invalid={field['aria-invalid'] || undefined}>
    <div className="code-field-viewport" id={viewportId} style={{ height: currentHeight }}>{editor}</div>
    <div className="code-field-resize" role="separator" tabIndex={0} aria-orientation="horizontal" aria-controls={viewportId}
      aria-label={resize.label} title={resize.label}
      aria-valuemin={resize.minHeight} aria-valuemax={resize.maxHeight} aria-valuenow={currentHeight}
      onPointerDown={(event) => {
        if (event.button !== 0 || !event.isPrimary) return
        drag.current = { pointer: event.pointerId, y: event.clientY, height: currentHeight }
        event.currentTarget.setPointerCapture(event.pointerId)
      }}
      onPointerMove={(event) => {
        const origin = drag.current
        if (origin?.pointer === event.pointerId) setHeight(Math.round(origin.height + event.clientY - origin.y))
      }}
      onLostPointerCapture={() => { drag.current = null }}
      onKeyDown={(event) => {
        const next = { ArrowDown: currentHeight + 24, ArrowUp: currentHeight - 24, Home: resize.minHeight, End: resize.maxHeight }[event.key]
        if (next === undefined) return
        event.preventDefault()
        setHeight(next)
        const handle = event.currentTarget
        requestAnimationFrame(() => handle.scrollIntoView({ block: 'nearest' }))
      }}
    />
  </div>
}
