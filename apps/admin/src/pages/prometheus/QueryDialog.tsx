import { useState } from 'react'
import { Button, Field, Modal } from '@console/components/ui'
import { CodeField } from '@console/components/editor/CodeField'
import { useI18n } from '@console/i18n'
import type { PrometheusConnection } from '@console/types'
import { RunPreview } from './RunPreview'

export function QueryDialog({ source, close }: { source: PrometheusConnection; close: () => void }) {
  const { t } = useI18n()
  const [expression, setExpression] = useState('')
  return (
    <Modal open onClose={close} size="lg" title={t('prometheus.debug')} description={source.name}
      footer={<Button onClick={close}>{t('common.close')}</Button>}>
      <div className="prometheus-form">
        <Field label="PromQL">
          <CodeField label="PromQL" language="promql" value={expression} onChange={setExpression} />
        </Field>
        <RunPreview expression={expression} connectionId={source.id} />
      </div>
    </Modal>
  )
}
