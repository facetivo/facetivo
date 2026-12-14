import { useEffect, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { workbenchApi as api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { press } from '@console/lib/analytics'
import { Button, Field, Input, Spinner, Textarea } from '@console/components/ui'
import { validateFields } from '@console/lib/validation'
import { DiscardChangesDialog } from '../../components/DiscardChangesDialog'
import { HandbookDefaultsDrawer } from '../../components/HandbookDefaultsDrawer'
import { useSpace } from '../../state/space'
import { PageHead, useUnsavedNavigation } from '../shell/Pane'
import { GroupDataAdmission } from './GroupDataAdmission'
import { MetricPatterns } from './MetricPatterns'

// What this space is, and what it prefers.
//
// Members have their own page; these settings describe the work rather than its readers.
export function SpaceSettingsPage() {
  const { t } = useI18n()
  const space = useSpace()
  if (space.personal) {
    return (
      <main className="wb-main">
        <PageHead variant="page"><h1 className="wb-page-title">{t('spaces.settings')}</h1></PageHead>
        <div className="wb-view">
          <div className="wb-settings wb-content-frame">
            <section className="wb-settings-section">
              <div className="wb-settings-head">
                <h2 className="wb-settings-title">{t('spaces.personal')}</h2>
                <p className="wb-settings-hint">{t('spaces.personalSettingsHint')}</p>
              </div>
            </section>
            <MetricPatterns group="" />
          </div>
        </div>
      </main>
    )
  }
  return (
    <main className="wb-main">
      <PageHead variant="page">
        <h1 className="wb-page-title">{t('spaces.settings')}</h1>
      </PageHead>
      <div className="wb-view">
        <div className="wb-settings wb-content-frame">
          {space.group ? (
            <>
              <GroupPanel key={space.group.id} />
              {space.canEdit ? <GroupHandbook key={space.group.id + ':handbook'} groupId={space.group.id} /> : null}
              {space.canEdit ? <GroupDataAdmission key={space.group.id + ':data'} groupId={space.group.id} /> : null}
              {space.canEdit ? <MetricPatterns key={space.group.id + ':metrics'} group={space.group.id} /> : null}
            </>
          ) : <Spinner />}
        </div>
      </div>
    </main>
  )
}

function GroupHandbook({ groupId }: { groupId: string }) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  return <section className="wb-settings-section">
    <header className="wb-settings-actions wb-handbook-defaults-head">
      <h2 className="wb-settings-title">{t('handbook.defaults')}</h2>
      <Button size="sm" onClick={() => setOpen(true)} aria-label={t('handbook.defaults')}>{t('handbook.configureDefaults')}</Button>
    </header>
    {open ? <HandbookDefaultsDrawer target={{ type: 'group', id: groupId, home: groupId }} onClose={() => setOpen(false)} /> : null}
  </section>
}

// The group's own row: everything the space says about itself, saved together. What it holds is
// shared by everybody answered here — that is the point of a space rather than a thread.
function GroupPanel() {
  const { t, errorText, fieldText } = useI18n()
  const space = useSpace()
  const group = space.group!
  const client = useQueryClient()
  const [name, setName] = useState(group.name)
  const [description, setDescription] = useState(group.description)
  const [instructions, setInstructions] = useState(group.instructions)
  const [saving, setSaving] = useState(false)
  const [failure, setFailure] = useState('')
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [saved, setSaved] = useState(false)

  useEffect(() => {
    setSaved(false)
    setFailure('')
    setErrors({})
  }, [name, description, instructions])

  // Nothing here reaches past this space: whether it is open to every account is a platform
  // decision, and it is made in the console rather than by whoever made the space.
  const dirty = name.trim() !== group.name || description.trim() !== group.description ||
    instructions.trim() !== group.instructions
  const navigation = useUnsavedNavigation(dirty)
  const readonly = !space.canEdit

  const nameIssue = Array.from(name.trim()).length > 60 ? t('validation.maxLength', { count: 60 }) : undefined
  const descriptionIssue = Array.from(description.trim()).length > 200 ? t('validation.maxLength', { count: 200 }) : undefined

  const save = async () => {
    if (readonly || saving || nameIssue || descriptionIssue || !name.trim()) return
    press('space.settings.save')
    setSaving(true)
    setFailure('')
    try {
      await api.updateGroup(group.id, {
        expectedVersion: group.version,
        name: name.trim(),
        description: description.trim(),
        instructions: instructions.trim(),
      })
      await client.invalidateQueries({ queryKey: ['groups'] })
      setSaved(true)
    } catch (error) {
      const fields = fieldText(error)
      setErrors(fields)
      if (!fields.name && !fields.description && !fields.instructions) setFailure(errorText(error))
    } finally {
      setSaving(false)
    }
  }

  return (
    <form className="wb-settings-section wb-space-profile" aria-labelledby="space-profile-title" noValidate onSubmit={(event) => {
      event.preventDefault()
      if (!readonly && !saving && dirty && validateFields(event.currentTarget)) void save()
    }}>
      <div className="wb-settings-head">
        <h2 id="space-profile-title" className="wb-settings-title">{t('spaces.settingsGroup')}</h2>
      </div>
      <div className="wb-space-profile-fields form-row">
        <Field label={t('groups.name')} htmlFor="space-name" error={errors.name} validation={nameIssue}><Input id="space-name" name="name" autoComplete="off" required disabled={readonly || saving} value={name} onChange={(event) => setName(event.target.value)} /></Field>
        <Field label={t('spaces.description')} htmlFor="space-description" error={errors.description} validation={descriptionIssue}><Input id="space-description" name="description" autoComplete="off" disabled={readonly || saving} value={description} onChange={(event) => setDescription(event.target.value)} /></Field>
      </div>
      <Field label={t('spaces.notes')} help={t('spaces.notesHint')} htmlFor="space-instructions" error={errors.instructions}>
        <Textarea id="space-instructions" name="instructions" disabled={readonly || saving} rows={5} value={instructions}
          placeholder={t('spaces.notesPlaceholder')}
          onChange={(event) => setInstructions(event.target.value)} />
      </Field>
      <div className="wb-settings-actions">
        <Button type="submit" variant="primary" loading={saving} disabled={readonly || !dirty}>
          {t('common.saveChanges')}
        </Button>
        {saved && !dirty ? <span className="wb-settings-note" role="status">{t('spaces.settingsSaved')}</span> : null}
        {failure ? <span className="wb-settings-error" role="alert">{failure}</span> : null}
      </div>
      <DiscardChangesDialog {...navigation.discardPrompt} />
    </form>
  )
}
