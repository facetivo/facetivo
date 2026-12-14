import { useEffect, useId, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, Field, Input, Modal, Select, Spinner, Textarea } from '@console/components/ui'
import { CodeField } from '@console/components/editor/CodeField'
import { PencilIcon, PlusIcon, SearchIcon, TrashIcon } from '@console/components/icons'
import { languageValue, LocalizedTextField, trimLocalizedValue } from '@console/components/LocalizedContent'
import { useI18n } from '@console/i18n'
import { ApiError, workbenchApi as api } from '@console/lib/api'
import { useContentLanguage } from '@console/state/contentLanguage'
import type { DatasetDefinition, WorkbenchDataset } from '@console/types'
import { ExpressionBuilder, type Formula } from '@console/components/dataset/editor/ExpressionBuilder'
import { DatasetFieldEmpty, DatasetFieldEntry, DatasetFieldProperties } from '@console/components/dataset/fields/DatasetFieldTree'
import { columnFromShape, definitionKindLabel, definitionReference, fieldDisplayName, measureFromShape } from '@console/components/dataset/fields/fieldMetadata'
import type { AnalysisChoice } from './analysis'
import { ConfigurationDrawer } from '../../components/ConfigurationDrawer'
import { PanelSearch } from '../shell/Pane'

const newDefinition: DatasetDefinition = { name: '', kind: 'metric', description: '', expression: '', version: 0 }

export function DatasetDefinitions({ home, source, canEdit, onAnalyze }: {
  home: string
  source: WorkbenchDataset
  canEdit: boolean
  onAnalyze: (choice: Partial<AnalysisChoice>) => void
}) {
  const { id: dataset, defaultLocale } = source
  const { t, errorText, fieldText, locale } = useI18n()
  const platformLocale = useContentLanguage()
  const client = useQueryClient()
  const key = ['dataset-definitions', home, dataset]
  const listing = useQuery({ queryKey: key, queryFn: () => api.datasetDefinitions(home, dataset) })
  const [search, setSearch] = useState('')
  const [selectedName, setSelectedName] = useState<string>()
  const [editor, setEditor] = useState<{ original: DatasetDefinition; draft: DatasetDefinition; generated?: Formula }>()
  const [retiring, setRetiring] = useState<DatasetDefinition>()
  const [reloading, setReloading] = useState(false)
  const newButton = useRef<HTMLButtonElement>(null)
  const searchInput = useRef<HTMLInputElement>(null)
  const id = useId()
  const draft = editor?.draft
  const shape = useQuery({
    queryKey: ['dataset-shape', home, source.slug, 'metadata'],
    queryFn: () => api.datasetShape(source.slug, { group: home, expressions: true }),
    enabled: Boolean(canEdit && draft),
  })
  const definitions = listing.data?.items ?? []
  const selected = definitions.find((definition) => definition.name === selectedName)
  const displayName = (definition: DatasetDefinition) => fieldDisplayName(definition, defaultLocale, locale)
  const term = search.trim().toLocaleLowerCase(locale)
  const shown = definitions.filter((definition) => [definition.name, ...Object.values(definition.labels ?? {}), definition.description, t(definitionKindLabel(definition))]
    .some((part) => part.toLocaleLowerCase(locale).includes(term)))

  const invalidate = () => {
    for (const queryKey of [key, ['dataset-sql-shape', home], ['dataset-shape', home], ['chart', home]]) {
      void client.invalidateQueries({ queryKey })
    }
  }
  const save = useMutation({
    mutationFn: (value: DatasetDefinition) => api.saveDatasetDefinition(home, dataset, value),
    onSuccess: (saved) => {
      client.setQueryData<{ items: DatasetDefinition[] }>(key, (previous) => ({
        items: [...(previous?.items ?? []).filter((item) => item.name !== saved.name), saved]
          .sort((a, b) => a.name.localeCompare(b.name)),
      }))
      if (!editor?.original.version) setSearch('')
      setSelectedName(saved.name)
      setEditor(undefined)
      invalidate()
    },
  })
  const retire = useMutation({
    mutationFn: (value: DatasetDefinition) => api.deleteDatasetDefinition(home, dataset, value),
    onSuccess: (_, value) => {
      client.setQueryData<{ items: DatasetDefinition[] }>(key, (previous) =>
        previous ? { items: previous.items.filter((item) => item.name !== value.name) } : previous)
      setSelectedName(undefined)
      setRetiring(undefined)
      invalidate()
      requestAnimationFrame(() => (searchInput.current ?? newButton.current)?.focus())
    },
  })
  const openEditor = (value: DatasetDefinition) => {
    save.reset()
    setEditor({ original: value, draft: value })
  }
  const closeDrawer = () => {
    setEditor(undefined)
    setSelectedName(undefined)
  }
  const conflict = save.error instanceof ApiError && save.error.status === 409
  const retireConflict = retire.error instanceof ApiError && retire.error.status === 409
  const fields = fieldText(save.error)
  const invalidName = Boolean(draft?.name && !/^[a-z_][a-z0-9_]*$/.test(draft.name.trim()))
  const labels = trimLocalizedValue(draft?.labels)
  const hasRequiredLabel = platformLocale ? Boolean(languageValue(labels, platformLocale)) : Boolean(labels)
  const dirty = Boolean(editor && (
    editor.original.name.trim() !== draft?.name.trim() || editor.original.kind !== draft?.kind ||
    editor.original.expression !== draft?.expression || editor.original.description !== draft?.description ||
    JSON.stringify(trimLocalizedValue(editor.original.labels)) !== JSON.stringify(labels)
  ))
  const set = (patch: Partial<DatasetDefinition>) => {
    if (!conflict || !draft?.version) save.reset()
    setEditor((current) => current && { ...current, draft: { ...current.draft, ...patch } })
  }
  const generate = (formula: Formula) => {
    if (!editor) return
    save.reset()
    const { draft, generated } = editor
    const autoName = !draft.version && (!draft.name.trim() || draft.name === generated?.name)
    const autoLabels = !labels || (!draft.version && JSON.stringify(draft.labels) === JSON.stringify(generated?.labels))
    setEditor({ ...editor, generated: formula, draft: {
      ...draft, expression: formula.expression,
      ...(autoName ? { name: formula.name } : {}), ...(autoLabels ? { labels: formula.labels } : {}),
    } })
  }
  const reload = async () => {
    setReloading(true)
    try {
      const fresh = await listing.refetch()
      if (!fresh.isSuccess) return
      const current = fresh.data.items.find((item) => item.name === draft?.name)
      if (current) openEditor(current)
      else closeDrawer()
    } finally {
      setReloading(false)
    }
  }
  const focusInput = useRef<HTMLInputElement>(null)
  const editButton = useRef<HTMLButtonElement>(null)
  const editingVersion = editor?.original.version
  const focusTarget = editingVersion === undefined ? editButton : editingVersion ? undefined : focusInput
  useEffect(() => {
    if (!focusTarget) return
    const frame = requestAnimationFrame(() => focusTarget.current?.focus())
    return () => cancelAnimationFrame(frame)
  }, [focusTarget, selectedName])

  return <section className="wb-dataset-definitions" aria-label={t('datasets.dataDefinitions')}>
    <div className="wb-dataset-field-toolbar wb-definition-toolbar">
      <PanelSearch value={search} inputRef={searchInput} onChange={setSearch}
        placeholder={t('datasets.dataDefinitionSearch')} icon={<SearchIcon size={15} />} />
      {canEdit && listing.data ? <Button ref={newButton} size="sm" variant="primary" iconLabel={t('datasets.dataDefinitionNew')}
        icon={<PlusIcon size={16} />} onClick={() => openEditor(newDefinition)} /> : null}
    </div>
    <div className="wb-dataset-inspector-scroll">
      <p className="field-hint">{t('datasets.localScope')}</p>
      {listing.isPending ? <div className="wb-dataset-notice" role="status"><Spinner /></div> : null}
      {listing.isError ? <div className="wb-dataset-notice" role="alert"><p className="field-error">{errorText(listing.error)}</p>
        <Button size="sm" onClick={() => void listing.refetch()}>{t('common.retry')}</Button></div> : null}
      {listing.isSuccess && !shown.length ? <DatasetFieldEmpty>
        {term ? t('common.nothingMatches') : t('datasets.dataDefinitionEmpty')}
      </DatasetFieldEmpty> : null}
      {shown.length ? <ul className="dataset-field-tree">
        {shown.map((definition) => <DatasetFieldEntry key={definition.name} name={displayName(definition)}
          type={t(definitionKindLabel(definition))} onSelect={() => setSelectedName(definition.name)} />)}
      </ul> : null}
    </div>
    {draft || selected ? <ConfigurationDrawer size={draft ? 'lg' : 'md'}
      title={draft ? t(draft.version ? 'datasets.dataDefinitionEdit' : 'datasets.dataDefinitionNew') : selected ? displayName(selected) : ''}
      initialFocusRef={focusTarget}
      onClose={closeDrawer} dirty={dirty} busy={save.isPending || reloading}
      canSave={dirty && !(draft?.version && conflict) && !invalidName && hasRequiredLabel && Boolean(draft?.name.trim() && draft.expression.trim())}
      onSave={draft ? () => save.mutate({ ...draft, name: draft.name.trim(), labels: typeof labels === 'object' ? labels : undefined }) : undefined}
      footer={selected && !draft ? <>
        <Button type="button" variant="secondary" onClick={() => onAnalyze(selected.kind === 'metric'
          ? { metric: definitionReference(selected), fn: '' } : { filter: selected.name })}>
          {t('datasets.useDefinition')}
        </Button>
        {canEdit ? <><Button type="button" variant="ghost" icon={<TrashIcon size={15} />} onClick={() => { retire.reset(); setRetiring(selected) }}>
          {t('datasets.dataDefinitionRetire')}
        </Button>
        <Button ref={editButton} type="button" variant="primary" icon={<PencilIcon size={15} />} onClick={() => openEditor(selected)}>
          {t('datasets.dataDefinitionEdit')}
        </Button></> : null}
      </> : undefined}>
      {draft ? <>
        <LocalizedTextField key={draft.name && draft.version ? draft.name : 'new'} tabs label={t('datasets.displayName')} inputRef={focusInput}
          value={draft.labels} maxLength={80} onChange={(value) => set({ labels: typeof value === 'object' ? value : undefined })} />
        {fields.labels ? <p role="alert" className="field-error">{fields.labels}</p> : null}
        <div className="wb-definition-form-row">
          <Field label={t('datasets.dataDefinitionKey')} help={draft.version || invalidName ? undefined : t('datasets.dataDefinitionKeyHint')}
            required validation={!draft.name.trim() ? t('validation.required') : undefined}
            error={conflict && !draft.version ? t('datasets.dataDefinitionTaken') : fields.name || (invalidName ? t('datasets.dataDefinitionKeyHint') : undefined)}
            htmlFor={id + '-name'}>
            <Input id={id + '-name'} value={draft.name} placeholder={draft.kind === 'filter' ? 'paid_orders' : 'net_revenue'} maxLength={64}
              className="mono" pattern="[a-z_][a-z0-9_]*" readOnly={Boolean(draft.version)}
              disabled={save.isPending || reloading} onChange={(event) => set({ name: event.target.value })} />
          </Field>
          <Field label={t('sql.fieldKind')} error={fields.kind}>
            <Select value={draft.kind} disabled={save.isPending || reloading} onChange={(event) => set({ kind: event.target.value === 'filter' ? 'filter' : 'metric' })}>
              <option value="metric">{t('datasets.dataDefinitionMetric')}</option>
              <option value="filter">{t('datasets.dataDefinitionFilter')}</option>
            </Select>
          </Field>
        </div>
        {shape.data ? <ExpressionBuilder key={draft.kind} kind={draft.kind} columns={shape.data.dataset.columns.map(columnFromShape)}
          measures={shape.data.dataset.measures.map(measureFromShape)} local={source.kind === 'table'}
          defaultLocale={defaultLocale} functions={shape.data.sqlFunctions}
          occupied={definitions.map((one) => one.name)} disabled={save.isPending || reloading || Boolean(conflict && draft.version)}
          expression={draft.expression} onApply={generate} /> : null}
        <Field htmlFor={id + '-expression'} label={t('datasets.columnExpression')}
          help={t('datasets.dataDefinitionExpressionHint')} error={fields.expression} required
          validation={!draft.expression.trim() ? t('validation.required') : undefined}>
          <CodeField id={id + '-expression'} label={t('datasets.columnExpression')} language="sql" autoFocus={Boolean(draft.version)}
            placeholder={draft.kind === 'metric' ? 'SUM(amount)' : "status = 'paid'"}
            value={draft.expression} readOnly={save.isPending || reloading} onChange={(expression) => set({ expression })} />
        </Field>
        <Field label={t('datasets.description')} error={fields.description}>
          <Textarea value={draft.description} rows={3} disabled={save.isPending || reloading} maxLength={500} onChange={(event) => set({ description: event.target.value })} />
        </Field>
        {save.isError && !conflict && !Object.keys(fields).length ? <p role="alert" className="field-error">{errorText(save.error)}</p> : null}
        {conflict && draft.version ? <div>
          <p className="field-error" role="alert">{t('datasets.dataDefinitionConflict')}</p>
          <Button type="button" size="sm" disabled={reloading} onClick={() => void reload()}>{t('datasets.dataDefinitionReload')}</Button>
          {listing.isError ? <p className="field-error" role="alert">{errorText(listing.error)}</p> : null}
        </div> : null}
      </> : selected ? <DatasetFieldProperties definition={selected} defaultLocale={defaultLocale} /> : null}
    </ConfigurationDrawer> : null}
    {retiring ? <Modal open size="sm" title={t('datasets.dataDefinitionRetire')} busy={retire.isPending || reloading}
      onClose={() => setRetiring(undefined)} footer={<>
        <Button variant="ghost" disabled={retire.isPending || reloading} onClick={() => setRetiring(undefined)}>{t('common.cancel')}</Button>
        {retireConflict ? <Button variant="primary" loading={reloading} onClick={async () => {
          setReloading(true)
          try {
            if ((await listing.refetch()).isSuccess) setRetiring(undefined)
          } finally {
            setReloading(false)
          }
        }}>{t('datasets.dataDefinitionReload')}</Button>
          : <Button variant="danger" loading={retire.isPending} onClick={() => retire.mutate(retiring)}>{t('datasets.dataDefinitionRetire')}</Button>}
      </>}>
      <p>{t('datasets.dataDefinitionRetireHint', { name: displayName(retiring) })}</p>
      {retire.isError ? <p role="alert" className="field-error">{errorText(retire.error)}</p> : null}
    </Modal> : null}
  </section>
}
