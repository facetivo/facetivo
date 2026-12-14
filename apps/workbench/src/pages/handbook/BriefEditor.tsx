import { validateFields } from '@console/lib/validation'
import { lazy, Suspense, useEffect, useId, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Button, Field, Input, Modal, Tabs, Textarea, Toggle } from '@console/components/ui'
import { CodeField } from '@console/components/editor/CodeField'
import { ChevronRightIcon, TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import { useToast } from '@console/state/toast'
import type { Brief, BriefInput } from '@console/types'
import { briefValidationMessage } from './briefValidation'

const Markdown = lazy(() => import('../../components/content/Markdown'))
type BriefDraft = Required<Pick<BriefInput, 'title' | 'body' | 'source' | 'applicability' | 'effectiveFrom' | 'effectiveUntil' | 'published'>>

const draftOf = (brief: Brief | undefined, initialPublished: boolean): BriefDraft => ({
  title: brief?.title ?? '', body: brief?.body ?? '', source: brief?.source ?? '', applicability: brief?.applicability ?? '',
  effectiveFrom: brief?.effectiveFrom ?? '', effectiveUntil: brief?.effectiveUntil ?? '', published: brief?.published ?? initialPublished,
})

export function BriefEditor({ brief, home, headSlot, initialPublished, onDirtyChange, onSaved, onContinue, onDeleted, onCancel }: {
  brief?: Brief
  home: string
  headSlot: HTMLElement | null
  initialPublished: boolean
  onDirtyChange: (dirty: boolean) => void
  onSaved: (brief: Brief) => void
  onContinue: (published: boolean) => void
  onDeleted: () => void
  onCancel: () => void
}) {
  const { t, errorText, fieldText } = useI18n()
  const { push } = useToast()
  const client = useQueryClient()
  const formId = useId()
  const bodyId = useId()
  const titleInput = useRef<HTMLInputElement>(null)
  const [baseline] = useState(() => draftOf(brief, initialPublished))
  const [draft, setDraft] = useState(baseline)
  const [bodyTab, setBodyTab] = useState<'edit' | 'preview'>('edit')
  const [confirmDelete, setConfirmDelete] = useState(false)
  const dirty = (Object.keys(draft) as (keyof BriefDraft)[]).some((key) => draft[key] !== baseline[key])
  useEffect(() => { onDirtyChange(dirty) }, [onDirtyChange, dirty])
  useEffect(() => () => onDirtyChange(false), [onDirtyChange])
  useEffect(() => { titleInput.current?.focus() }, [])

  const refresh = () => { void client.invalidateQueries({ queryKey: ['briefs', home] }) }
  const save = useMutation({
    mutationFn: (carryOn: boolean) => {
      const data = { ...draft, title: draft.title.trim(), source: draft.source.trim(), applicability: draft.applicability.trim() }
      const request = brief ? api.updateBrief(brief.id, { ...data, expectedVersion: brief.version }) :
        api.createBrief({ ...data, groupId: home || undefined })
      return request.then(({ brief: stored }) => ({ stored, carryOn }))
    },
    onSuccess: ({ stored, carryOn }) => {
      client.setQueryData(['brief', home, stored.id], { brief: stored })
      refresh()
      if (carryOn) {
        push('success', t('handbook.briefSaved'))
        onContinue(stored.published)
      } else onSaved(stored)
    },
  })
  const remove = useMutation({
    mutationFn: () => api.deleteBrief(brief!.id, brief!.version),
    onSuccess: () => { refresh(); onDeleted() },
  })
  const set = <K extends keyof BriefDraft>(key: K, value: BriefDraft[K]) => {
    if (save.isError) save.reset()
    setDraft((old) => ({ ...old, [key]: value }))
  }
  const busy = save.isPending || remove.isPending
  const invalidDates = draft.effectiveFrom && draft.effectiveUntil && draft.effectiveFrom > draft.effectiveUntil
  const bodyIssue = !draft.body.trim() ? t('validation.required')
    : Array.from(draft.body.replace(/\r\n?/g, '\n')).length > 20000 ? t('validation.maxLength', { count: 20000 }) : undefined
  const valid = Boolean(draft.title.trim() && !bodyIssue && !invalidDates)
  const errors = Object.fromEntries(Object.entries(fieldText(save.error)).map(([key, message]) => [key, briefValidationMessage(message, t)]))
  const head = <header className="configuration-resource-head">
    <h1 className="wb-resource-title" title={draft.title}>{draft.title.trim() || t('handbook.newBrief')}</h1>
    <div className="preset-actions">
      {brief ? <Button variant="ghost" size="sm" className="btn-danger-text" disabled={busy} iconLabel={t('common.delete')}
        icon={<TrashIcon size={16} />} onClick={() => setConfirmDelete(true)} /> : null}
      <Button variant="ghost" size="sm" disabled={busy} onClick={onCancel}>{t('common.cancel')}</Button>
      <Button type="submit" form={formId} variant="primary" size="sm" loading={save.isPending && !save.variables}
        disabled={!dirty || busy}>{t(draft.published ? (brief?.published ? 'common.save' : 'handbook.publish') : 'handbook.saveDraft')}</Button>
    </div>
  </header>

  return <>
    {headSlot ? createPortal(head, headSlot) : head}
    <form id={formId} className="handbook-editor wb-content-frame" noValidate onSubmit={(event) => {
      event.preventDefault()
      if (bodyIssue) setBodyTab('edit')
      if (!busy && dirty && validateFields(event.currentTarget) && valid) save.mutate(false)
    }}>
      <Field label={t('presets.name')} error={errors.title}>
        <Input ref={titleInput} required maxLength={200} disabled={busy} value={draft.title} onChange={(event) => set('title', event.target.value)} />
      </Field>
      <section className="preset-body-section" aria-label={t('presets.body')}>
        <div className="preset-body-toolbar"><span>{t('presets.body')} <span aria-hidden="true">*</span></span>
          <Tabs id={bodyId} value={bodyTab} label={t('presets.body')} onChange={setBodyTab} items={[
            { value: 'edit', label: t('common.edit') }, { value: 'preview', label: t('docs.viewPreview') },
          ]} />
        </div>
        <div id={`${bodyId}-panel-edit`} role="tabpanel" aria-labelledby={`${bodyId}-tab-edit`} hidden={bodyTab !== 'edit'}>
          <Field label={t('presets.body')} hideLabel required error={errors.body} validation={bodyIssue}>
            <CodeField label={t('presets.body')} language="markdown" height="22rem" readOnly={busy} value={draft.body}
              onChange={(body) => set('body', body)} />
          </Field>
        </div>
        <div id={`${bodyId}-panel-preview`} role="tabpanel" aria-labelledby={`${bodyId}-tab-preview`} hidden={bodyTab !== 'preview'}>
          {bodyTab === 'preview' ? <Suspense fallback={null}><Markdown text={draft.body} charts={false} /></Suspense> : null}
        </div>
      </section>
      <details className="configuration-disclosure" open={Boolean(errors.source || errors.applicability || errors.effectiveFrom || errors.effectiveUntil) || undefined}>
        <summary className="configuration-summary">{t('handbook.details')}<ChevronRightIcon size={14} /></summary>
        <div className="handbook-edit-details">
          <Field label={t('handbook.source')} error={errors.source}>
            <Input maxLength={2048} disabled={busy} value={draft.source} onChange={(event) => set('source', event.target.value)} />
          </Field>
          <Field label={t('handbook.applicability')} error={errors.applicability}>
            <Textarea rows={2} maxLength={1000} disabled={busy} value={draft.applicability}
              onChange={(event) => set('applicability', event.target.value)} />
          </Field>
          <div className="handbook-edit-dates">
            <Field label={t('handbook.effectiveFrom')} error={errors.effectiveFrom}>
              <Input type="date" disabled={busy} value={draft.effectiveFrom} onChange={(event) => set('effectiveFrom', event.target.value)} />
            </Field>
            <Field label={t('handbook.effectiveUntil')} error={invalidDates ? t('handbook.invalidDates') : errors.effectiveUntil}>
              <Input type="date" disabled={busy} value={draft.effectiveUntil} onChange={(event) => set('effectiveUntil', event.target.value)} />
            </Field>
          </div>
        </div>
      </details>
      <div className="handbook-edit-footer">
        <div className="handbook-publish-control">
          <Toggle checked={draft.published} disabled={busy} label={t('handbook.publish')} onChange={(published) => set('published', published)} />
          {t('handbook.publish')}
        </div>
        {!brief ? <Button type="button" size="sm" disabled={!dirty || !valid || busy} loading={save.isPending && save.variables}
          onClick={(event) => { if (validateFields(event.currentTarget.form)) save.mutate(true) }}>{t('handbook.saveAndContinue')}</Button> : null}
      </div>
      {save.isError ? <p className="field-error" role="alert">{errorText(save.error)}</p> : null}
    </form>
    <Modal open={confirmDelete} size="sm" title={t('common.delete')} busy={remove.isPending} onClose={() => setConfirmDelete(false)}
      footer={<><Button onClick={() => setConfirmDelete(false)} disabled={remove.isPending}>{t('common.cancel')}</Button>
        <Button variant="danger" loading={remove.isPending} onClick={() => remove.mutate()}>{t('common.delete')}</Button></>}>
      <p>{brief?.title}</p>
      {remove.isError ? <p className="field-error" role="alert">{errorText(remove.error)}</p> : null}
    </Modal>
  </>
}
