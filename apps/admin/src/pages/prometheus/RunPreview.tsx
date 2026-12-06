import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Button, Field, Input, Pagination, Select } from '@console/components/ui'
import { PlayIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { adminApi } from '@console/lib/api'
import { PrometheusSamples } from '@console/components/PrometheusSamples'
import type { PrometheusRunInput } from '@console/types'

const pageSize = 30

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
  const [page, setPage] = useState(1)
  const run = useMutation({
    mutationFn: ({ id, input }: { id: string; input: PrometheusRunInput }) => adminApi.prometheus.run(id, input),
    onSuccess: () => setPage(1),
  })
  const errors = fieldText(run.error)
  const ready = Boolean(expression.trim() &&
    (mode === 'instant' || (start && end && /^\d+$/.test(step) && Number(step) > 0)))
  const iso = (value: string) => value ? new Date(value).toISOString() : undefined
  const result = run.variables?.id === connectionId && run.variables?.input.expression === expression ? run.data?.result : undefined
  const total = result?.series.reduce((sum, series) => sum + series.samples.length, 0) ?? 0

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
            <Input type="datetime-local" value={start} onChange={(event) => setStart(event.target.value)} />
          </Field>
          <Field label={t('prometheus.end')}>
            <Input type="datetime-local" value={end} onChange={(event) => setEnd(event.target.value)} />
          </Field>
        </div>
        <Field label={t('prometheus.step')} error={errors.range} help={t('prometheus.stepHelp')}>
          <Input type="number" value={step} min={1} onChange={(event) => setStep(event.target.value)} />
        </Field>
      </> : null}
      <div className="prometheus-run-actions">
        <Button type="button" variant="primary" disabled={!ready || run.isPending} icon={<PlayIcon size={14} />} onClick={() => run.mutate({
          id: connectionId,
          input: {
            expression,
            ...(mode === 'instant' ? { at: iso(at) } : { start: iso(start), end: iso(end), stepSeconds: Number(step) }),
          },
        })}>{t(run.isPending ? 'prometheus.running' : 'prometheus.run')}</Button>
      </div>
      {run.isError ? <p className="field-error" role="alert">{errors.expression ?? errors.range ?? errors.at ?? errorText(run.error)}</p> : null}
      {result ? <>
        <PrometheusSamples result={result} offset={(page - 1) * pageSize} limit={pageSize} />
        {total > pageSize ? <Pagination page={page} pageSize={pageSize} total={total} onPageChange={setPage} /> : null}
      </> : null}
    </section>
  )
}
