import { useId, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, Field, IconButton, Input, Modal, Select, Spinner } from '@console/components/ui'
import { ChevronDownIcon, CopyIcon, PencilIcon, PlusIcon, TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { ApiError, workbenchApi as api } from '@console/lib/api'
import type { DatasetDefinition } from '@console/types'
import { copyText } from '../../clipboard'

const newDefinition: DatasetDefinition = { name: '', kind: 'metric', description: '', expression: '', version: 0 }

export function DatasetDefinitions({ home, dataset, canEdit }: {
  home: string
  dataset: string
  canEdit: boolean
}) {
  const { t, errorText, fieldText } = useI18n()
  const client = useQueryClient()
  const key = ['dataset-definitions', home, dataset]
  const listing = useQuery({ queryKey: key, queryFn: () => api.datasetDefinitions(home, dataset) })
  const [draft, setDraft] = useState<DatasetDefinition>()
  const [retiring, setRetiring] = useState<DatasetDefinition>()
  const [expanded, setExpanded] = useState('')
  const [copied, setCopied] = useState('')
  const form = useId()

  const changed = () => {
    setDraft(undefined)
    setRetiring(undefined)
    for (const queryKey of [key, ['dataset-sql-shape', home], ['dataset-shape', home]]) {
      void client.invalidateQueries({ queryKey })
    }
  }
  const save = useMutation({ mutationFn: (value: DatasetDefinition) => api.saveDatasetDefinition(home, dataset, value), onSuccess: changed })
  const retire = useMutation({ mutationFn: (value: DatasetDefinition) => api.deleteDatasetDefinition(home, dataset, value), onSuccess: changed })
  const edit = (value: DatasetDefinition) => { save.reset(); setDraft(value) }
  const errors = fieldText(save.error)
  const conflict = save.error instanceof ApiError && save.error.status === 409
  const set = (patch: Partial<DatasetDefinition>) => {
    if (!conflict) save.reset()
    setDraft((current) => current && { ...current, ...patch })
  }

  return <section className="wb-dataset-definitions" aria-label={t('datasets.dataDefinitions')}>
    <div className="wb-dataset-definition-toolbar">
      <p className="field-hint">{t('datasets.dataDefinitionSQLHint')}</p>
      {canEdit && listing.isSuccess ? <Button size="sm" icon={<PlusIcon size={14} />} onClick={() => edit(newDefinition)}>
        {t('datasets.dataDefinitionNew')}
      </Button> : null}
    </div>
    {listing.isPending ? <Spinner /> : null}
    {listing.isError ? <div role="alert"><p className="field-error">{errorText(listing.error)}</p>
      <Button size="sm" onClick={() => void listing.refetch()}>{t('common.retry')}</Button></div> : null}
    {listing.isSuccess && !listing.data.items.length ? <p className="muted">{t('datasets.dataDefinitionEmpty')}</p> : null}
    {listing.data?.items.length ? <table className="wb-dataset-fields-table wb-dataset-definition-table">
      <thead><tr><th>{t('datasets.dataDefinitionKey')}</th><th>{t('sql.fieldKind')}</th>
        <th><span className="wb-visually-hidden">{t('common.actions')}</span></th></tr></thead>
      <tbody>{listing.data.items.map((one) => {
        const reference = '@' + one.name
        return <DefinitionRow key={one.name} definition={one} open={expanded === one.name}
          copied={copied === one.name} canEdit={canEdit} toggle={() => setExpanded(expanded === one.name ? '' : one.name)}
          copy={async () => { if (await copyText(reference)) setCopied(one.name) }}
          edit={() => edit(one)} retire={() => { retire.reset(); setRetiring(one) }} />
      })}</tbody>
    </table> : null}
    {draft ? <Modal open title={t(draft.version ? 'datasets.dataDefinitionEdit' : 'datasets.dataDefinitionNew')}
      busy={save.isPending} onClose={() => setDraft(undefined)}
      footer={<>
        <Button variant="ghost" disabled={save.isPending} onClick={() => setDraft(undefined)}>{t('common.cancel')}</Button>
        <Button type="submit" form={form} variant="primary" loading={save.isPending}
          disabled={conflict || !draft.name.trim() || !draft.expression.trim()}>{t('common.saveChanges')}</Button>
      </>}>
      <form id={form} className="form-stack" onSubmit={(event) => {
        event.preventDefault()
        if (!save.isPending && !conflict && draft.name.trim() && draft.expression.trim()) {
          save.mutate({ ...draft, name: draft.name.trim() })
        }
      }}>
        <Field label={t('datasets.dataDefinitionKey')} hint={t('datasets.dataDefinitionKeyHint')} error={errors.name}>
          <Input value={draft.name} placeholder="net_revenue" maxLength={64} className="mono" required
            pattern="[a-z_][a-z0-9_]*" disabled={save.isPending || Boolean(draft.version)} onChange={(event) => set({ name: event.target.value })} />
        </Field>
        <Field label={t('sql.fieldKind')} error={errors.kind}>
          <Select value={draft.kind} disabled={save.isPending} onChange={(event) => set({ kind: event.target.value === 'filter' ? 'filter' : 'metric' })}>
            <option value="metric">{t('datasets.dataDefinitionMetric')}</option>
            <option value="filter">{t('datasets.dataDefinitionFilter')}</option>
          </Select>
        </Field>
        <Field htmlFor={form + '-expression'} label={t('datasets.measureExpression')}
          hint={t('datasets.dataDefinitionExpressionHint')} error={errors.expression}>
          <textarea id={form + '-expression'} className="textarea mono" rows={3} spellCheck={false} required
            placeholder={draft.kind === 'metric' ? 'SUM(amount)' : "status = 'paid'"} maxLength={4000}
            value={draft.expression} disabled={save.isPending} onChange={(event) => set({ expression: event.target.value })} />
        </Field>
        <Field label={t('datasets.description')} error={errors.description}>
          <Input value={draft.description} disabled={save.isPending} maxLength={500} onChange={(event) => set({ description: event.target.value })} />
        </Field>
        {save.isError && !Object.keys(errors).length ? <p role="alert" className="field-error">{errorText(save.error)}</p> : null}
        {conflict ? <Button size="sm" onClick={() => { setDraft(undefined); void listing.refetch() }}>
          {t('datasets.reloadAccess')}
        </Button> : null}
      </form>
    </Modal> : null}
    {retiring ? <Modal open size="sm" title={t('datasets.dataDefinitionRetire')} busy={retire.isPending}
      onClose={() => setRetiring(undefined)} footer={<>
        <Button variant="ghost" disabled={retire.isPending} onClick={() => setRetiring(undefined)}>{t('common.cancel')}</Button>
        <Button variant="danger" loading={retire.isPending} onClick={() => retire.mutate(retiring)}>{t('datasets.dataDefinitionRetire')}</Button>
      </>}>
      <p className="modal-copy">{t('datasets.dataDefinitionRetireHint', { name: retiring.name })}</p>
      {retire.isError ? <p role="alert" className="field-error">{errorText(retire.error)}</p> : null}
    </Modal> : null}
  </section>
}

function DefinitionRow({ definition, open, canEdit, copied, toggle, copy, edit, retire }: {
  definition: DatasetDefinition
  open: boolean
  canEdit: boolean
  copied: boolean
  toggle: () => void
  copy: () => void
  edit: () => void
  retire: () => void
}) {
  const { t } = useI18n()
  const reference = '@' + definition.name
  return <>
    <tr>
      <td><button className="wb-dataset-field-name" type="button" aria-expanded={open} onClick={toggle}>
        <ChevronDownIcon size={11} />
        <code title={reference}>{reference}</code>
      </button></td>
      <td>{t(definition.kind === 'metric' ? 'datasets.dataDefinitionMetric' : 'datasets.dataDefinitionFilter')}</td>
      <td><div className="wb-dataset-definition-actions">
        <IconButton label={copied ? t('shared.copied') : t('datasets.content.copyField', { name: reference })} onClick={copy}><CopyIcon size={14} /></IconButton>
        {canEdit ? <>
          <IconButton label={t('datasets.dataDefinitionEdit')} onClick={edit}><PencilIcon size={14} /></IconButton>
          <IconButton label={t('datasets.dataDefinitionRetire')} onClick={retire}><TrashIcon size={14} /></IconButton>
        </> : null}
      </div></td>
    </tr>
    {open ? <tr><td colSpan={3}><div className="wb-dataset-field-detail">
      {definition.description ? <p>{definition.description}</p> : null}
      <pre>{definition.expression}</pre>
      <p className="muted">{t('datasets.dataDefinitionVersion', { version: definition.version })}</p>
    </div></td></tr> : null}
  </>
}
