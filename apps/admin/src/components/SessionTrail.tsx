import { useQuery } from '@tanstack/react-query'
import { Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { api } from '@console/lib/api'

/** One step of a visit: where the person was, and what they did there. */
interface Step {
  at: string
  entity: string
  entityId: string
  action: string
  /** How long the page was read, on the step that ends it: the only one where the number is real. */
  ms: number | null
}

function clock(at: string, locale: string): string {
  return new Date(at).toLocaleTimeString(locale, { hour12: false })
}

function stay(ms: number | null): string {
  if (ms === null) return ''
  if (ms < 1000) return `${ms}ms`
  if (ms < 60_000) return `${(ms / 1000).toFixed(0)}s`
  const minutes = Math.floor(ms / 60_000)
  return `${minutes}m${String(Math.round((ms % 60_000) / 1000)).padStart(2, '0')}s`
}

/**
 * One visit, as the steps it went through: the page first, then what happened on it.
 *
 * The heartbeat is not a step — it says nothing a person did — so it is left out; opening, leaving
 * and pressing something are the three that answer "what did they do here".
 */
export function SessionTrail({ sessionId }: { sessionId: string }) {
  const { t, locale } = useI18n()
  const sequence = useQuery({
    queryKey: ['sessionSequence', sessionId],
    queryFn: () => api.sessionSequence(sessionId),
    enabled: Boolean(sessionId),
  })

  if (sequence.isPending) {
    return (
      <div className="panel-loading">
        <Spinner />
      </div>
    )
  }

  const steps: Step[] = []
  for (const step of sequence.data?.items ?? []) {
    const open = { at: step.occurredAt, entity: step.entity, entityId: step.entityId }
    if (step.name === 'page.view') {
      steps.push({ ...open, action: t('insights.actionOpen'), ms: null })
    } else if (step.name === 'page.leave') {
      const ms = Number(step.props.visibleMs)
      steps.push({ ...open, action: t('insights.actionLeave'), ms: Number.isFinite(ms) ? ms : null })
    } else if (step.name === 'ui.click') {
      const target = typeof step.props.target === 'string' ? step.props.target : ''
      if (target) steps.push({ ...open, action: target, ms: null })
    }
  }

  if (steps.length === 0) return <p className="insight-empty">{t('insights.noTrail')}</p>

  return (
    <table className="data-table">
      <colgroup>
        <col style={{ width: '5.5rem' }} />
        <col style={{ width: '9rem' }} />
        <col />
        <col style={{ width: '5rem' }} />
      </colgroup>
      <thead>
        <tr>
          <th>{t('insights.at')}</th>
          <th>{t('insights.page')}</th>
          <th>{t('insights.action')}</th>
          <th className="num">{t('insights.stayed')}</th>
        </tr>
      </thead>
      <tbody>
        {steps.map((step, index) => (
          <tr key={`${step.at}:${index}`}>
            <td className="mono">{clock(step.at, locale)}</td>
            <td>
              {step.entity}
              {step.entityId ? <span className="mono"> · {step.entityId.slice(0, 8)}</span> : null}
            </td>
            <td className="mono">{step.action}</td>
            <td className="num">{stay(step.ms)}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}
