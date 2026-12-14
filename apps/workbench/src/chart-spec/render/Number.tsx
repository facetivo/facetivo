import { useI18n } from '@console/i18n'
import { figure } from '../model/format'
import type { PanelFormat } from '../model/spec'
import { comparisonName, type Change } from '../model/compare'
import { ChangeText } from './Table'

// A number is one cell, and that is all it is: anything longer is a table wearing a number's
// name, and the caller decides that, not this. The caption is the column the answer came back
// under, which is the one thing a lone figure cannot say about itself — unless the card it sits in
// already says it, in which case it is the same word twice and the caller leaves it out.
export function Number({
  value,
  caption,
  format,
  locale,
  changes,
  color,
  plus,
}: {
  value: unknown
  caption?: string
  format?: PanelFormat
  locale?: string
  /** The figure against earlier periods: one line under it, nothing else. */
  changes?: Change[]
  /** The ink a sign rule gives this figure, when it has one. */
  color?: string
  /** A sign rule asks for a leading + on a positive figure. */
  plus?: boolean
}) {
  const { t, locale: uiLocale } = useI18n()
  const reading = locale ?? uiLocale
  const text = figure(value, format, reading)
  const numeric = typeof value === 'number' ? value : parseFloat(String(value))
  const shown = plus && isFinite(numeric) && numeric > 0 && !text.trim().startsWith('+') ? `+${text}` : text
  return (
    <p className="wb-chart-number">
      <span className="wb-chart-number-value" title={shown} style={color ? { color } : undefined}>
        {shown}
      </span>
      {caption ? <span className="wb-chart-number-caption">{caption}</span> : null}
      {changes && changes.length > 0 ? (
        <span className="wb-chart-number-compare">
          {changes.map((one, at) => (
            <span key={one.kind} className="wb-chart-number-change">
              {at > 0 ? (
                <span className="wb-chart-number-sep" aria-hidden="true">
                  ·
                </span>
              ) : null}
              <span className="wb-chart-number-kind">{comparisonName(one.kind, one.offset, t)}
                {one.display === 'baseline' ? ` · ${t('dashboards.compareBaseline')}` : null}</span>
              <ChangeText one={one} locale={reading} blank="—" format={format} />
            </span>
          ))}
        </span>
      ) : null}
    </p>
  )
}
