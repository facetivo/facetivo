import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Field, IconButton, Input, Select } from '@console/components/ui'
import { PlayIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { adminApi } from '@console/lib/api'
import { utf8Length } from '@console/lib/validation'
import { PrometheusSamples } from '@console/components/PrometheusSamples'
import type { PrometheusRunInput } from '@console/types'

function localTime(date: Date) {
  return new Date(date.getTime() - date.getTimezoneOffset() * 60_000).toISOString().slice(0, 16)
}

export function RunPreview({ expression, connectionId }: { expression: string; connectionId: string }) {
  const { t, errorText, fieldText } = useI18n()
  const [mode, setMode] = useState<'instant' | 'range'>('instant')
  const [at, setAt] = useState('')
  const [start, setStart] = useState(() => localTime(new Date(Date.now() - 60 * 60_000)))
  const [end, setEnd] = useState(() => localTime(new Date()))
  const [step, setStep] = useState('60')
  const run = useMutation({
    mutationFn: ({ id, input }: { id: string; input: PrometheusRunInput }) => adminApi.prometheus.run(id, input),
  })
  const errors = fieldText(run.error)
  const elapsed = (Date.parse(end) - Date.parse(start)) / 1000
  const validStep = /^\d+$/.test(step) && Number(step) > 0 && Number(step) <= 31 * 86400
  const endIssue = start && end && (!Number.isFinite(elapsed) || elapsed <= 0 || elapsed > 31 * 86400)
    ? t('validation.prometheusRange') : undefined
  const stepIssue = validStep && elapsed / Number(step) >= 500 ? t('validation.prometheusSamples') : undefined
  const ready = Boolean(expression.trim() && utf8Length(expression.trim()) <= 16384 &&
    (mode === 'instant' || (start && end && validStep && !endIssue && !stepIssue)))
  const iso = (value: string) => value ? new Date(value).toISOString() : undefined
  const result = run.variables?.id === connectionId && run.variables?.input.expression === expression ? run.data?.result : undefined

  return (
    <section className="prometheus-form" aria-label={t('prometheus.preview')}>
      <div className="prometheus-fields">
        <Field label={t('prometheus.evaluation')}>
          <Select value={mode} onChange={(event) => setMode(event.target.value === 'range' ? 'range' : 'instant')}>
            <option value="instant">{t('prometheus.instant')}</option>
            <option value="range">{t('prometheus.range')}</option>
          </Select>
        </Field>
        {mode === 'instant' ? <Field label={t('prometheus.at')} help={t('prometheus.atHelp')} error={errors.at}>
          <Input type="datetime-local" value={at} onChange={(event) => setAt(event.target.value)} />
        </Field> : null}
      </div>
      {mode === 'range' ? <>
        <div className="prometheus-fields">
          <Field label={t('prometheus.start')}>
            <Input type="datetime-local" required value={start} onChange={(event) => setStart(event.target.value)} />
          </Field>
          <Field label={t('prometheus.end')} error={endIssue}>
            <Input type="datetime-local" required value={end} onChange={(event) => setEnd(event.target.value)} />
          </Field>
        </div>
        <Field label={t('prometheus.step')} error={stepIssue ?? errors.range} help={t('prometheus.stepHelp')}>
          <Input type="number" required value={step} min={1} max={2678400} onChange={(event) => setStep(event.target.value)} />
        </Field>
      </> : null}
      <div className="prometheus-run-actions">
        <IconButton type="button" label={t(run.isPending ? 'prometheus.running' : 'prometheus.run')}
          disabled={!ready} loading={run.isPending} onClick={() => run.mutate({
          id: connectionId,
          input: {
            expression,
            ...(mode === 'instant' ? { at: iso(at) } : { start: iso(start), end: iso(end), stepSeconds: Number(step) }),
          },
        })}><PlayIcon size={16} /></IconButton>
      </div>
      {run.isError ? <p className="field-error" role="alert">{errors.expression ?? errors.range ?? errors.at ?? errorText(run.error)}</p> : null}
      {result ? <PrometheusSamples key={run.submittedAt} result={result} /> : null}
    </section>
  )
}
