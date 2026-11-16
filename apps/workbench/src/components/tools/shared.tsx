import type { ReactNode } from 'react'

/** The narrow accessors every view uses: a tool result is JSON, and its shape is not guaranteed. */
export const object = (value: unknown): Record<string, unknown> =>
  value !== null && typeof value === 'object' && !Array.isArray(value) ? (value as Record<string, unknown>) : {}

export const text = (value: unknown): string | undefined =>
  typeof value === 'string' && value.trim() !== '' ? value : undefined

export const count = (value: unknown): number | undefined =>
  typeof value === 'number' && Number.isFinite(value) ? value : undefined

export const flag = (value: unknown): boolean => value === true

export const list = (value: unknown): unknown[] => (Array.isArray(value) ? value : [])

export function Field({ label, value }: { label: string; value: ReactNode }) {
  if (value === undefined || value === null || value === '') return null
  return (
    <div className="tool-field">
      <span className="tool-field-label">{label}</span>
      <span className="tool-field-value">{value}</span>
    </div>
  )
}

/** One sentence about the result, said in words rather than assembled from fragments. */
export function Note({ children }: { children?: ReactNode }) {
  if (children === undefined || children === null || children === '') return null
  return <p className="tool-note">{children}</p>
}

/** A small piece of metadata that names itself: a format, a count, a type. */
export function Chip({ children }: { children?: ReactNode }) {
  if (children === undefined || children === null || children === '') return null
  return <span className="tool-chip">{children}</span>
}
