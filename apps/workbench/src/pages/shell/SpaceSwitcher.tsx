import { useRef, useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { useQueryClient } from '@tanstack/react-query'
import { workbenchApi as api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { press } from '@console/lib/analytics'
import { Button, Field, Input, Menu, Modal } from '@console/components/ui'
import type { MenuItem } from '@console/components/ui'
import { ChevronDownIcon, GroupsIcon, PlusIcon, UserIcon } from '@console/components/icons'
import { PERSONAL_SPACE, spaceHref, useSpace } from '../../state/space'
import { sectionFor, spaceSectionPath } from './Shell'

export function SpaceSwitcher({ keep }: { keep: string }) {
  const { t, errorText } = useI18n()
  const space = useSpace()
  const navigate = useNavigate()
  const client = useQueryClient()
  const nameInput = useRef<HTMLInputElement>(null)
  const [creating, setCreating] = useState(false)
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [saving, setSaving] = useState(false)
  const [failure, setFailure] = useState('')

  const go = (key: string) => {
    if (space.is(key)) return
    const section = spaceSectionPath(sectionFor(keep), key === PERSONAL_SPACE)
    navigate(spaceHref(key, section))
  }

  const create = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (saving || !name.trim()) return
    press('space.create')
    setSaving(true)
    setFailure('')
    void api
      .createGroup({ name, description })
      .then(({ group }) => {
        setCreating(false)
        setName('')
        setDescription('')
        void client.invalidateQueries({ queryKey: ['groups'] })
        navigate(spaceHref(group.id))
      })
      .catch((error) => setFailure(errorText(error)))
      .finally(() => setSaving(false))
  }

  const groups = space.group && !space.groups.some((group) => group.id === space.group?.id)
    ? [space.group, ...space.groups] : space.groups
  const items: MenuItem[] = [
    {
      label: t('spaces.personal'),
      id: PERSONAL_SPACE,
      icon: <UserIcon size={15} />,
      checked: space.personal,
      onSelect: () => go(PERSONAL_SPACE),
    },
    ...groups.map((group) => ({
      label: group.name,
      id: group.id,
      title: group.name,
      icon: <GroupsIcon size={15} />,
      checked: group.id === space.key,
      onSelect: () => go(group.id),
    })),
    ...(space.hasMoreGroups ? [{ label: t('common.loadMore'), disabled: space.groupsLoading, onSelect: space.loadMoreGroups }] : []),
    ...(space.groupsError ? [{ label: t('common.retry'), onSelect: space.retryGroups }] : []),
    {
      label: t('spaces.new'),
      icon: <PlusIcon size={15} />,
      onSelect: () => setCreating(true),
    },
  ]

  const label = space.group?.name ?? t('spaces.personal')

  const trigger = (
    <span className="wb-space-trigger" title={label}>
      <span className="wb-space-glyph">
        {space.personal ? <UserIcon size={15} /> : <GroupsIcon size={15} />}
      </span>
      <span className="wb-space-name">{label}</span>
      <ChevronDownIcon size={13} />
    </span>
  )

  return (
    <>
      <Menu
        label={label}
        align="start"
        panelClassName="wb-space-menu"
        panelWidth={288}
        trigger={trigger}
        items={items}
      />
      <Modal
        open={creating}
        busy={saving}
        initialFocusRef={nameInput}
        onClose={() => { if (!saving) setCreating(false) }}
        title={t('spaces.newTitle')}
        footer={
          <>
            <Button variant="secondary" disabled={saving} onClick={() => setCreating(false)}>
              {t('common.cancel')}
            </Button>
            <Button type="submit" form="create-space" variant="primary" loading={saving} disabled={!name.trim()}>
              {t('spaces.newTitle')}
            </Button>
          </>
        }
      >
        <form className="wb-space-create" id="create-space" onSubmit={create}>
          <Field label={t('groups.name')} htmlFor="create-space-name">
            <Input ref={nameInput} id="create-space-name" value={name} placeholder={t('spaces.namePlaceholder')}
              disabled={saving} onChange={(event) => setName(event.target.value)} />
          </Field>
          <Field label={t('common.description')} htmlFor="create-space-description">
            <Input id="create-space-description" value={description} placeholder={t('groups.descriptionPlaceholder')}
              disabled={saving} onChange={(event) => setDescription(event.target.value)} />
          </Field>
          {failure ? <p className="field-error" role="alert">{failure}</p> : null}
        </form>
      </Modal>
    </>
  )
}
