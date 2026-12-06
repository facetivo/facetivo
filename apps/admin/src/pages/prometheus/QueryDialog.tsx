import { useState } from 'react'
import { Button, Field, Modal } from '@console/components/ui'
import { CodeField } from '@console/components/editor/CodeField'
import { useI18n } from '@console/i18n'
import { utf8Length } from '@console/lib/validation'
import type { PrometheusConnection } from '@console/types'
import { RunPreview } from './RunPreview'

export function QueryDialog({ source, close }: { source: PrometheusConnection; close: () => void }) {
  const { t } = useI18n()
  const [expression, setExpression] = useState('')
  return (
    <Modal open onClose={close} size="lg" title={t('prometheus.debug')} description={source.name}
      footer={<Button onClick={close}>{t('common.close')}</Button>}>
      <div className="prometheus-form">
        <Field label="PromQL" required validation={!expression.trim() ? t('validation.required')
          : utf8Length(expression.trim()) > 16384 ? t('validation.maxBytes', { count: 16384 }) : undefined}>
          <CodeField label="PromQL" language="promql" value={expression} onChange={setExpression} />
        </Field>
        <RunPreview expression={expression} connectionId={source.id} />
      </div>
    </Modal>
  )
}
