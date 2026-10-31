import { useEffect, useState } from 'react'
import { createPortal } from 'react-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Button, Field, Input, Select } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { api } from '@console/lib/api'
import type { Preset, PresetKind, PresetPayload } from '@console/types'

/**
 * One preset, edited in the place the list points at.
 *
 * The body is the whole of it: a playbook is steps, a guideline is rules, and the platform does not
 * read either — it puts the text in front of the model and lets the two kinds differ only in how many
 * of them a context may hold.
 */
export default function PresetEditor({
  preset,
  home,
  onSaved,
  onDeleted,
  onDirtyChange,
  headSlot,
}: {
  preset: Preset | null
  /** The space a new preset is written into: '' is the person's own, otherwise a group. */
  home: string
  onSaved: (preset: Preset) => void
  onDeleted: () => void
  onDirtyChange?: (dirty: boolean) => void
  /** The page's title row, where this editor is one surface of a page rather than the page. */
  headSlot?: HTMLElement | null
}) {
  const { t, errorText } = useI18n()
  const queryClient = useQueryClient()

  const [key, setKey] = useState(preset?.key ?? '')
  const [kind, setKind] = useState<PresetKind>(preset?.kind ?? 'guideline')
  const [title, setTitle] = useState(preset?.title ?? '')
  const [body, setBody] = useState(preset?.body ?? '')
  const [baseline, setBaseline] = useState({ key, kind, title, body })
  const [error, setError] = useState('')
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
        expectedVersion: preset?.version,
      }
      // A preset is written into the space it is written in; moving one later would change who can
      // see it, and that is a different decision from fixing a typo in it.
      if (!preset && home) payload.groupId = home
      return preset ? api.updatePreset(preset.id, payload) : api.createPreset(payload)
    },
    onSuccess: (answer, draft) => {
      setBaseline(draft)
      refresh()
      setError('')
      onSaved(answer.preset)
    },
    onError: (err) => setError(errorText(err)),
  })

  const remove = useMutation({
    mutationFn: () => api.deletePreset((preset as Preset).id, (preset as Preset).version),
    onSuccess: () => {
      refresh()
      onDeleted()
    },
    onError: (err) => setError(errorText(err)),
  })

  const head = (
      <header className="wb-doc-head">
        <span className="wb-doc-kind">{t('presets.title')}</span>
        <h1 className="wb-doc-read-title">{title.trim() || t('presets.new')}</h1>
        <div className="preset-actions">
          {preset ? (
            <Button
              variant="ghost"
              size="sm"
              className="btn-danger-text"
              loading={remove.isPending}
              onClick={() => remove.mutate()}
            >
              {t('common.delete')}
            </Button>
          ) : null}
          <Button
            variant="primary"
            size="sm"
            loading={save.isPending}
            onClick={() => save.mutate({ key, kind, title, body })}
          >
            {t('common.save')}
          </Button>
        </div>
      </header>
  )

  return (
    <>
      {headSlot ? createPortal(head, headSlot) : null}
      <div className="wb-doc-editor wb-preset-editor">
        {headSlot ? null : head}

      <div className="preset-form">
        <div className="form-row">
          <Field label={t('presets.key')} htmlFor="preset-key" hint={t('presets.keyHint')}
            error={undefined}>
            <Input id="preset-key" value={key} spellCheck={false} autoCapitalize="none"
              onChange={(event) => setKey(event.target.value)} />
          </Field>
          <Field label={t('presets.kind')} htmlFor="preset-kind">
            <Select id="preset-kind" value={kind}
              onChange={(event) => setKind(event.target.value as PresetKind)}>
              <option value="playbook">{t('presets.kind.playbook')}</option>
              <option value="guideline">{t('presets.kind.guideline')}</option>
            </Select>
          </Field>
        </div>

        <Field label={t('presets.name')} htmlFor="preset-title">
          <Input id="preset-title" value={title}
            onChange={(event) => setTitle(event.target.value)} />
        </Field>

        <Field label={t('presets.body')} htmlFor="preset-body">
          <textarea id="preset-body" className="text-area mono" rows={18} value={body}
            spellCheck={false} onChange={(event) => setBody(event.target.value)} />
        </Field>

        {error ? <p className="field-error">{error}</p> : null}
      </div>
      </div>
    </>
  )
}
