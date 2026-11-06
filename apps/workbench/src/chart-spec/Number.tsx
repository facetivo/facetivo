import type { NumberFormat } from '@console/types'
import { figure, toneOf } from './format'

// A number is one cell, and that is all it is: anything longer is a table wearing a number's
// name, and the caller decides that, not this. The caption is the column the answer came back
// under, which is the one thing a lone figure cannot say about itself.
export function Number({
  value,
  caption,
  format,
}: {
  value: unknown
  caption?: string
  format?: NumberFormat
}) {
  const tone = toneOf(value, format)
  return (
    <p className="wb-chart-number">
      <span className={`wb-chart-number-value${tone ? ` wb-chart-tone-${tone}` : ''}`}>
        {figure(value, format)}
      </span>
      {caption ? <span className="wb-chart-number-caption">{caption}</span> : null}
    </p>
  )
}
