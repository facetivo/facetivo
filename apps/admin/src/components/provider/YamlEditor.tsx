import { lazy, Suspense } from 'react'

const Monaco = lazy(() => import('./MonacoYaml'))

/**
 * The one YAML field in the console.
 *
 * Monaco is a few megabytes for one box, so it is loaded when the box is first shown. Until then this
 * is a plain textarea: the two take the same input, and a field that appears a moment before it can
 * highlight anything reads better than a dialog that waits on an editor.
 */
export function YamlEditor({
  value,
  onChange,
  placeholder,
}: {
  value: string
  onChange: (next: string) => void
  placeholder?: string
}) {
  return (
    <Suspense
      fallback={
        <textarea
          className="text-area mono"
          rows={4}
          value={value}
          placeholder={placeholder}
          onChange={(event) => onChange(event.target.value)}
          spellCheck={false}
        />
      }
    >
      <Monaco value={value} onChange={onChange} />
    </Suspense>
  )
}
