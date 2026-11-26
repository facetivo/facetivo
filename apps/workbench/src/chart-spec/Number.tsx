import { useI18n } from '@console/i18n'
import { figure } from './format'
import type { PanelFormat } from './spec'
import type { Change } from './compare'
import { ChangeText, KIND_TEXT } from './Table'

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
}: {
  value: unknown
  caption?: string
  format?: PanelFormat
  locale?: string
  /** The figure against earlier periods: one line under it, nothing else. */
  changes?: Change[]
}) {
  const { t, locale: uiLocale } = useI18n()
  const reading = locale ?? uiLocale
  return (
    <p className="wb-chart-number">
      <span className="wb-chart-number-value">{figure(value, format, reading)}</span>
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
              <span className="wb-chart-number-kind">{t(KIND_TEXT[one.kind])}</span>
              <ChangeText one={one} locale={reading} blank="—" />
            </span>
          ))}
        </span>
      ) : null}
    </p>
  )
}
