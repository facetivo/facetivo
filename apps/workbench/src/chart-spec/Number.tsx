import { dashboardFigure as figure } from './format'
import { numberTone, type NumberFormat } from '@console/lib/number-format'

// A number is one cell, and that is all it is: anything longer is a table wearing a number's
// name, and the caller decides that, not this. The caption is the column the answer came back
// under, which is the one thing a lone figure cannot say about itself.
export function Number({
  value,
  caption,
  format,
  locale,
}: {
  value: unknown
  caption?: string
  format?: NumberFormat
  locale?: string
}) {
  const text = figure(value, format, locale)
  const tone = numberTone(value, format)
  return (
    <p className="wb-chart-number wb-chart-standard">
      <span className={`wb-chart-number-value${text === '-' ? ' fl' : tone ? ` wb-chart-standard-${tone}` : ''}`}>{text}</span>
      {caption ? <span className="wb-chart-number-caption">{caption}</span> : null}
    </p>
  )
}
