import { lazy, Suspense } from 'react'
import { useFieldControl, useFieldInteraction } from '../ui'
import type { CodeEditorProps } from './CodeEditor'

const CodeEditor = lazy(() => import('./CodeEditor'))

export function CodeField({ id, height = '9rem', ...props }: Omit<CodeEditorProps, 'id'> & { id?: string; height?: string }) {
  const { label, value, onChange, readOnly, placeholder } = props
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
  return <div className="code-field" data-invalid={field['aria-invalid'] || undefined} style={{ height }}>
    <Suspense fallback={<textarea {...field} aria-label={label} value={value} readOnly={readOnly}
      placeholder={placeholder} spellCheck={false} onChange={(event) => change(event.target.value)} />}>
      <CodeEditor {...props} onChange={change} id={field.id} descriptionId={field['aria-describedby']}
        required={props.required || field['aria-required']} invalid={field['aria-invalid'] === true} />
    </Suspense>
  </div>
}
