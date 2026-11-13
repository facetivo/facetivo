import { useQuery } from '@tanstack/react-query'
import { Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { api } from '@console/lib/api'

/** Seconds since the visit started. Same-second events show nothing rather than a column of `+0s`. */
function offset(from: string, at: string): string {
  const seconds = Math.max(0, Math.round((new Date(at).getTime() - new Date(from).getTime()) / 1000))
  if (seconds === 0) return ''
  if (seconds < 60) return `+${seconds}s`
  return `+${Math.floor(seconds / 60)}m${String(seconds % 60).padStart(2, '0')}s`
}

/**
 * One visit, in the order it happened. Where somebody went and how long they stayed — never what was
 * on the page.
 */
export function SessionTrail({ sessionId }: { sessionId: string }) {
  const { t } = useI18n()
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

  const steps = sequence.data?.items ?? []
  if (steps.length === 0) return <p className="insight-empty">{t('insights.noTrail')}</p>
  const started = steps[0].occurredAt

  return (
    <ol className="trail">
      {steps.map((step, index) => (
        <li key={`${step.occurredAt}:${index}`}>
          <span className="step">{offset(started, step.occurredAt)}</span>
          <span className="what">{step.name}</span>
          <span className="where">
            {step.entity}
            {step.entityId ? ` · ${step.entityId.slice(0, 8)}` : ''}
          </span>
          <span className="howlong">
            {typeof step.props.visibleMs === 'number' ? `${Math.round(Number(step.props.visibleMs) / 1000)}s` : ''}
          </span>
        </li>
      ))}
    </ol>
  )
}
