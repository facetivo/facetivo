import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useQueryClient } from '@tanstack/react-query'
import { api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { press } from '@console/lib/analytics'
import { Button, Menu, Modal } from '@console/components/ui'
import type { MenuItem } from '@console/components/ui'
import { ChevronDownIcon, GroupsIcon, PlusIcon, UserIcon } from '@console/components/icons'
import { PERSONAL_SPACE, useSpace } from '../../state/space'
import { useDocumentTrust } from '../../state/documentTrust'
import { useAuth } from '@console/state/auth'

/**
 * Which space you are in, and the way to another one. It sits above the sections because it is
 * above them: the sections are the same six everywhere, and what changes when you switch is whose
 * work you are looking at.
 *
 * Switching keeps the section — comparing this group's pages with your own is one click, not two —
 * except for the one section a personal space does not have.
 */
export function SpaceSwitcher({ keep, collapsed }: { keep: string; collapsed: boolean }) {
  const { t } = useI18n()
  const space = useSpace()
  const navigate = useNavigate()
  const client = useQueryClient()
  const [creating, setCreating] = useState(false)
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [saving, setSaving] = useState(false)
  const [failure, setFailure] = useState('')
  const { user } = useAuth()
  // A setting about this place, stored by the server: the same answer on every device. A personal
  // space has no group to name, so what it vouches for is this person's own pages — the same row
  // that "always trust my own pages" writes from a page.
  const documentTrust = useDocumentTrust(user?.id)
  const trustedHere = space.personal
    ? documentTrust.trustsSelf()
    : documentTrust.trustsSpace(space.key)

  const go = (key: string) => {
    if (space.is(key)) return
    const section = key === PERSONAL_SPACE && keep === '/members' ? '' : keep
    navigate(`/s/${key}${section}`)
  }

  const create = () => {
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
        navigate(`/s/${group.id}`)
      })
      .catch(() => setFailure(t('groups.nameTaken')))
      .finally(() => setSaving(false))
  }

  const items: MenuItem[] = [
    {
      label: t('spaces.personal'),
      icon: <UserIcon size={15} />,
      checked: space.personal,
      onSelect: () => go(PERSONAL_SPACE),
    },
    ...space.groups.map((group) => ({
      label: group.name,
      icon: <GroupsIcon size={15} />,
      checked: group.id === space.key,
      onSelect: () => go(group.id),
    })),
    {
      // No icon: a check drawn beside the label is indistinguishable from the check that says the
      // answer is on, and this item is a toggle whose state has to be readable at a glance.
      label: t('spaces.documentScripts'),
      // A page that runs as written is a page whose scripts execute. Trusting a space is the
      // standing answer to that question for every page in it.
      checked: trustedHere,
      disabled: documentTrust.pending,
      onSelect: () =>
        space.personal
          ? documentTrust.setTrust('user', user?.id ?? '', !trustedHere)
          : documentTrust.setTrust('group', space.key, !trustedHere),
    },
    {
      label: t('spaces.new'),
      icon: <PlusIcon size={15} />,
      onSelect: () => setCreating(true),
    },
  ]

  const label = space.group?.name ?? t('spaces.personal')

  const trigger = (
    <span className="wb-space-trigger" title={label}>
      <span className={`wb-space-glyph${space.personal ? ' wb-space-glyph-self' : ''}`}>
        {space.personal ? <UserIcon size={15} /> : <GroupsIcon size={15} />}
      </span>
      {collapsed ? null : (
        <>
          <span className="wb-space-name">{label}</span>
          <ChevronDownIcon size={13} />
        </>
      )}
    </span>
  )

  return (
    <>
      <Menu
        label={label}
        panelWidth={244}
        // Beside a column of names the list belongs under the name it is switching; beside a column
        // of icons there is nothing to open under, so it opens to the right of the rail.
        side={collapsed ? 'right' : 'below'}
        trigger={trigger}
        header={
          <>
            <p className="menu-panel-header-name">{label}</p>
            <p className="menu-panel-header-meta">
              {space.personal
                ? t('spaces.personalHint')
                : t(
                    space.group?.memberCount === 1
                      ? 'groups.memberCountOne'
                      : 'groups.memberCountOther',
                    { count: space.group?.memberCount ?? 0 },
                  )}
            </p>
          </>
        }
        items={items}
      />
      <Modal
        open={creating}
        onClose={() => setCreating(false)}
        title={t('spaces.newTitle')}
        footer={
          <>
            <Button variant="secondary" onClick={() => setCreating(false)}>
              {t('common.cancel')}
            </Button>
            <Button variant="primary" loading={saving} disabled={!name.trim()} onClick={create}>
              {t('spaces.newTitle')}
            </Button>
          </>
        }
      >
        <label className="wb-field">
          <span className="wb-field-label">{t('groups.name')}</span>
          <input
            className="wb-search-input"
            value={name}
            placeholder={t('spaces.namePlaceholder')}
            onChange={(event) => setName(event.target.value)}
          />
        </label>
        <label className="wb-field">
          <span className="wb-field-label">{t('common.description')}</span>
          <input
            className="wb-search-input"
            value={description}
            placeholder={t('groups.descriptionPlaceholder')}
            onChange={(event) => setDescription(event.target.value)}
          />
        </label>
        {failure ? <p className="wb-field-error">{failure}</p> : null}
      </Modal>
    </>
  )
}
