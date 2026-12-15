import { useState } from 'react'
import { Button, Combobox, Field, Modal, Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import type { DocumentFormat } from '@console/types'
import { useDashboardDatasets } from '../../pages/dashboards/model/datasets'
import { DatasetAnalysis } from '../../pages/datasets/DatasetAnalysis'

export default function InsertData({ home, format, close, apply }: {
  home: string
  format: DocumentFormat
  close: () => void
  apply: (value: string) => void
}) {
  const { t, errorText } = useI18n()
  const [slug, setSlug] = useState('')
  const datasets = useDashboardDatasets(home)
  const choices = (datasets.data ?? []).filter((one) => one.canQuery)
  const selected = choices.some((one) => one.slug === slug)
  return <Modal open size={selected ? 'xl' : 'md'} title={t('datasets.analysisInsert')} description={t('datasets.analysisInsertHint')} onClose={close}>
    {datasets.isPending ? <Spinner /> : datasets.isError ? <div role="alert">
      <p className="field-error">{errorText(datasets.error)}</p>
      <Button size="sm" onClick={() => void datasets.refetch()}>{t('common.retry')}</Button>
    </div> : !choices.length ? <p role="status">{t('datasets.analysisUnavailable')}</p> : <>
      <Field label={t('datasets.analysisSelectSource')}>
        <Combobox className="wb-dataset-picker" value={slug} onChange={setSlug} placeholder={t('datasets.analysisSelectSource')}
          options={choices.map((one) => ({ value: one.slug, label: one.name, keywords: one.slug }))} />
      </Field>
      {selected ? <DatasetAnalysis slug={slug} home={home} insert={{ format, apply }} /> : null}
    </>}
  </Modal>
}
