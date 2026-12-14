import { validateFields } from '@console/lib/validation'
import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Button, Field, Input, Modal } from '@console/components/ui'
import { TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import type { Preset, PresetKind, PresetPayload } from '@console/types'
import { CodeField } from '@console/components/editor/CodeField'
import '../../pages/configuration.css'

const Markdown = lazy(() => import('../content/Markdown'))

/**
 * One preset, edited in the place the list points at.
 *
 * The body is the whole of it: a playbook is steps, a guideline is rules, and the platform does not
 * read either — it puts the text in front of the model and lets the two kinds differ only in how many
 * of them a context may hold.
 */
export default function PresetEditor({
  preset,
  kind,
  home,
  onSaved,
  onDeleted,
  onCancel,
  onDirtyChange,
  headSlot,
  canDelete,
}: {
  preset: Preset | null
  kind: PresetKind
  /** The space a new preset is written into: '' is the person's own, otherwise a group. */
  home: string
  onSaved: (preset: Preset) => void
  onDeleted: () => void
  onCancel: () => void
  onDirtyChange?: (dirty: boolean) => void
  /** The page's title row, where this editor is one surface of a page rather than the page. */
  headSlot?: HTMLElement | null
  canDelete: boolean
}) {
  const { t, fieldText, errorText } = useI18n()
  const queryClient = useQueryClient()

  const [key, setKey] = useState(preset?.key ?? '')
  const [title, setTitle] = useState(preset?.title ?? '')
  const [body, setBody] = useState(preset?.body ?? '')
  const [preview, setPreview] = useState(false)
  const [baseline, setBaseline] = useState({ key, kind, title, body })
  const [error, setError] = useState('')
  const [confirming, setConfirming] = useState(false)
  const version = useRef(preset?.version)
  const savedPreset = useRef(preset)
  const current = useRef({ key, kind, title, body })
  current.current = { key, kind, title, body }
  const dirty =
    key !== baseline.key || kind !== baseline.kind || title !== baseline.title || body !== baseline.body

  useEffect(() => {
    onDirtyChange?.(dirty)
  }, [dirty, onDirtyChange])

  useEffect(() => () => onDirtyChange?.(false), [onDirtyChange])

  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: ['presets'] })
  }

  const save = useMutation({
    mutationFn: (draft: Pick<PresetPayload, 'key' | 'kind' | 'title' | 'body'>) => {
      const payload: PresetPayload = {
        key: draft.key.trim(),
        kind: draft.kind,
        title: draft.title.trim(),
        body: draft.body,
        expectedVersion: version.current,
      }
      // A preset is written into the space it is written in; moving one later would change who can
      // see it, and that is a different decision from fixing a typo in it.
      if (!savedPreset.current && home) payload.groupId = home
      return savedPreset.current ? api.updatePreset(savedPreset.current.id, payload) : api.createPreset(payload)
    },
    onSuccess: (answer, draft) => {
      version.current = answer.preset.version
      savedPreset.current = answer.preset
      setBaseline({ key: answer.preset.key, kind: answer.preset.kind, title: answer.preset.title, body: answer.preset.body })
      queryClient.setQueryData(['handbook-preset', home, answer.preset.id], answer)
      refresh()
      setError('')
      if (JSON.stringify(current.current) === JSON.stringify(draft)) onSaved(answer.preset)
    },
    onError: (err) => setError(errorText(err)),
  })

  const remove = useMutation({
    mutationFn: () => {
      if (!savedPreset.current) throw new Error('No preset selected')
      return api.deletePreset(savedPreset.current.id, version.current ?? savedPreset.current.version)
    },
    onSuccess: () => {
      refresh()
      onDeleted()
    },
    onError: (err) => setError(errorText(err)),
  })

  const form = useRef<HTMLDivElement>(null)
  const fields = fieldText(save.error)
  const keyIssue = key.trim() && !/^[a-z0-9][a-z0-9._-]{0,59}$/.test(key.trim()) ? t('validation.presetKey') : undefined
  const titleIssue = Array.from(title.trim()).length > 120 ? t('validation.maxLength', { count: 120 }) : undefined
  const bodyIssue = Array.from(body).length > 20000 ? t('validation.maxLength', { count: 20000 }) : undefined
  const saveCurrent = () => {
    if (bodyIssue) setPreview(false)
    if (validateFields(form.current) && !bodyIssue) save.mutate({ key, kind, title, body })
  }

  const head = (
      <header className="configuration-resource-head">
        <h1 className="wb-resource-title" title={title}>{title.trim() || t(kind === 'playbook' ? 'handbook.newPlaybook' : 'handbook.newGuideline')}</h1>
        {dirty ? <span className="configuration-dirty">{t('agents.unsaved')}</span> : null}
        <div className="preset-actions">
          {preset && canDelete ? (
            <Button
              variant="ghost"
              size="sm"
              className="btn-danger-text"
              loading={remove.isPending}
              disabled={save.isPending || remove.isPending}
              iconLabel={t('common.delete')}
              icon={<TrashIcon size={16} />}
              onClick={() => setConfirming(true)}
            />
          ) : null}
          <Button variant="ghost" size="sm" disabled={save.isPending || remove.isPending} onClick={onCancel}>{t('common.cancel')}</Button>
          <Button
            variant="primary"
            size="sm"
            loading={save.isPending}
            disabled={!dirty || remove.isPending}
            onClick={saveCurrent}
          >
            {t('common.save')}
          </Button>
        </div>
      </header>
  )

  return (
    <>
      {headSlot ? createPortal(head, headSlot) : null}
      <div className="wb-doc-editor wb-preset-editor configuration-preset">
        {headSlot ? null : head}

      <div className="preset-form wb-content-frame" ref={form}>
        <Field label={t('presets.name')} htmlFor="preset-title" error={fields.title} validation={titleIssue}>
          <Input id="preset-title" required value={title} onChange={(event) => { setTitle(event.target.value); if (save.isError) save.reset() }} />
        </Field>
        <Field label={t('presets.key')} htmlFor="preset-key" help={t('presets.keyHint')} error={fields.key} validation={keyIssue}>
          <Input id="preset-key" required value={key} spellCheck={false} autoCapitalize="none"
            onChange={(event) => { setKey(event.target.value); if (save.isError) save.reset() }} />
        </Field>

        <section className="preset-body-section" aria-label={t('presets.body')}>
          <div className="preset-body-toolbar">
            <span>{t('presets.body')}</span>
            <div className="configuration-tabs" role="tablist" aria-label={t('presets.body')}
              onKeyDown={(event) => {
                if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return
                event.preventDefault()
                const next = event.key === 'Home' ? false : event.key === 'End' ? true : !preview
                setPreview(next)
                document.getElementById(next ? 'preset-preview-tab' : 'preset-edit-tab')?.focus()
              }}>
              <button type="button" role="tab" id="preset-edit-tab" aria-selected={!preview} tabIndex={preview ? -1 : 0}
                aria-controls="preset-edit-panel" onClick={() => setPreview(false)}>{t('common.edit')}</button>
              <button type="button" role="tab" id="preset-preview-tab" aria-selected={preview} tabIndex={preview ? 0 : -1}
                aria-controls="preset-preview-panel" onClick={() => setPreview(true)}>{t('docs.viewPreview')}</button>
            </div>
          </div>
          <div id="preset-edit-panel" role="tabpanel" aria-labelledby="preset-edit-tab" hidden={preview}>
            <Field label={t('presets.body')} hideLabel error={fields.body} validation={bodyIssue}>
              <CodeField id="preset-body" label={t('presets.body')} language="markdown" height="22rem"
                value={body} onChange={(value) => { setBody(value); if (save.isError) save.reset() }} />
            </Field>
          </div>
          <div id="preset-preview-panel" className="preset-preview" role="tabpanel" aria-labelledby="preset-preview-tab" hidden={!preview}>
            {preview ? <Suspense fallback={<p role="status">{t('workbench.resourcesWait')}</p>}><Markdown text={body} /></Suspense> : null}
          </div>
        </section>

        {error ? <p className="field-error">{error}</p> : null}
      </div>
      </div>
      <Modal open={confirming} onClose={() => { if (!remove.isPending) setConfirming(false) }} title={t('common.delete')} size="sm"
        footer={<><Button disabled={remove.isPending} onClick={() => setConfirming(false)}>{t('common.cancel')}</Button><Button variant="danger" loading={remove.isPending} onClick={() => remove.mutate()}>{t('common.delete')}</Button></>}>
        <p>{preset?.title || preset?.key}</p>
        {error ? <p className="field-error" role="alert">{error}</p> : null}
      </Modal>
    </>
  )
}
