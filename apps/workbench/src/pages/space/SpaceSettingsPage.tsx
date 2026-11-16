import { useEffect, useState } from 'react'
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@console/lib/api'
import type { GroupMemberRole, User } from '@console/types'
import { useAuth } from '@console/state/auth'
import { useI18n } from '@console/i18n'
import { press } from '@console/lib/analytics'
import { Button, IconButton, Spinner } from '@console/components/ui'
import { PlusIcon, TrashIcon } from '@console/components/icons'
import LoadMore from '../../components/LoadMore'
import { nextPage, useLoaded } from '../../paging'
import { useSpace } from '../../state/space'
import { PageHead } from '../shell/Pane'

// A roster is read top to bottom; twenty at a time is enough to see who is here.
const ROSTER_PAGE = 20

// What this space is, and what it prefers.
//
// A space is a place people work in, so the things about the place belong here rather than in a
// console: its name, what it is for, the notes every thread in it is answered with, and whether
// there are any other people in it at all. A personal space has no roster and no name to change, but
// it does have a preference — whether its own pages run as written — and that is the same kind of
// setting, so it lives on the same page instead of only inside a document's prompt.
export function SpaceSettingsPage() {
  const { t } = useI18n()
  const space = useSpace()
  if (space.personal) {
    // A personal space holds one person's work, so there is nobody for a rule to be shared with —
    // and no name, roster or notes to keep. The page says so rather than offering a form that
    // changes nothing.
    return (
      <main className="wb-main">
        <PageHead><h1 className="wb-page-title">{t('spaces.settings')}</h1></PageHead>
        <div className="wb-view">
          <div className="wb-settings">
            <section className="wb-settings-section">
              <div className="wb-settings-head">
                <h2 className="wb-settings-title">{t('spaces.personal')}</h2>
                <p className="wb-settings-hint">{t('spaces.personalSettingsHint')}</p>
              </div>
            </section>
          </div>
        </div>
      </main>
    )
  }
  return (
    <main className="wb-main">
      <PageHead>
        <h1 className="wb-page-title">{t('spaces.settings')}</h1>
      </PageHead>
      <div className="wb-view">
        <div className="wb-settings">
          {space.group ? (
            <>
              <GroupPanel key={space.group.id} />
              <PeoplePanel />
            </>
          ) : <Spinner />}
        </div>
      </div>
    </main>
  )
}

// The group's own row: everything the space says about itself, saved together. What it holds is
// shared by everybody answered here — that is the point of a space rather than a thread.
function GroupPanel() {
  const { t } = useI18n()
  const space = useSpace()
  const group = space.group!
  const client = useQueryClient()
  const [name, setName] = useState(group.name)
  const [description, setDescription] = useState(group.description)
  const [instructions, setInstructions] = useState(group.instructions)
  const [saving, setSaving] = useState(false)
  const [failure, setFailure] = useState('')
  const [saved, setSaved] = useState(false)

  useEffect(() => {
    setSaved(false)
    setFailure('')
  }, [name, description, instructions])

  // Nothing here reaches past this space: whether it is open to every account is a platform
  // decision, and it is made in the console rather than by whoever made the space.
  const dirty = name.trim() !== group.name || description.trim() !== group.description ||
    instructions.trim() !== group.instructions

  const save = async () => {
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
    } catch {
      setFailure(t('spaces.settingsSaveFailed'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <section className="wb-settings-section">
      <div className="wb-settings-head">
        <h2 className="wb-settings-title">{t('spaces.settingsGroup')}</h2>
        <p className="wb-settings-hint">{t('spaces.settingsGroupHint')}</p>
      </div>
      <label className="wb-field">
        <span className="wb-field-label">{t('groups.name')}</span>
        <input className="wb-search-input" value={name} onChange={(event) => setName(event.target.value)} />
      </label>
      <label className="wb-field">
        <span className="wb-field-label">{t('spaces.description')}</span>
        <input className="wb-search-input" value={description}
          onChange={(event) => setDescription(event.target.value)} />
      </label>
      <label className="wb-field">
        <span className="wb-field-label">{t('spaces.notes')}</span>
        <textarea className="textarea" rows={5} value={instructions}
          placeholder={t('spaces.notesPlaceholder')}
          onChange={(event) => setInstructions(event.target.value)} />
        <span className="wb-field-hint">{t('spaces.notesHint')}</span>
      </label>
      <div className="wb-settings-actions">
        <Button variant="primary" loading={saving} disabled={!dirty || saving || !name.trim()} onClick={save}>
          {t('common.saveChanges')}
        </Button>
        {saved && !dirty ? <span className="wb-settings-note" role="status">{t('spaces.settingsSaved')}</span> : null}
        {failure ? <span className="wb-settings-error" role="alert">{failure}</span> : null}
      </div>
    </section>
  )
}

// Who else is here, and what each of them may do. The roster lives on this page rather than on one of
// its own: a space has one place to be described, and who is in it is part of that description.
function PeoplePanel() {
  const { t } = useI18n()
  const { can, user } = useAuth()
  const space = useSpace()
  const group = space.group!
  const client = useQueryClient()
  const [query, setQuery] = useState('')

  const membersQuery = useInfiniteQuery({
    queryKey: ['groups', group.id, 'members'],
    queryFn: ({ pageParam }) => api.groupMembers(group.id, { page: pageParam, pageSize: ROSTER_PAGE }),
    initialPageParam: 1,
    getNextPageParam: nextPage,
  })
  const members = useLoaded(membersQuery.data)
  const total = membersQuery.data?.pages.at(-1)?.total ?? 0
  const me = members.find((one) => one.id === user?.id)
  // Three ways to be one of the people who run a space: you made it, you were made a manager of it,
  // or you administer the platform.
  const mayManage = group.createdBy === user?.id || me?.role === 'manager' || can('platform:groups:members')

  // Only while somebody is looking for one: the directory is not something to draw by default.
  const candidatesQuery = useQuery({
    queryKey: ['users', 'group-add', query],
    queryFn: () => api.listUsers({ q: query, pageSize: 6 }),
    enabled: mayManage && query.trim().length > 0,
  })
  const here = new Set(members.map((one) => one.id))
  const candidates = (candidatesQuery.data?.items ?? []).filter((one) => !here.has(one.id))

  const refresh = () => void client.invalidateQueries({ queryKey: ['groups'] })
  const add = (one: User) => {
    press('member.invite')
    void api.addGroupMember(group.id, one.id).then(() => { setQuery(''); refresh() })
  }
  const remove = (one: User) =>
    void api.removeGroupMember(group.id, one.id).then(refresh)
  const setRole = (one: User, role: GroupMemberRole) =>
    void api.setGroupMemberRole(group.id, one.id, role).then(refresh)

  return (
    <section className="wb-settings-section">
      <div className="wb-settings-head">
        <h2 className="wb-settings-title">{t('spaces.people')}</h2>
        <p className="wb-settings-hint">
          {t(total === 1 ? 'groups.memberCountOne' : 'groups.memberCountOther', { count: total })}
        </p>
      </div>
      {mayManage ? (
        <div className="wb-group-add">
          <label className="wb-search">
            <input placeholder={t('groups.addPlaceholder')} value={query}
              aria-label={t('groups.addPlaceholder')} onChange={(event) => setQuery(event.target.value)} />
          </label>
          {query.trim() ? (
            <div className="wb-group-candidates">
              {candidatesQuery.isPending ? <p className="wb-list-empty"><Spinner /></p>
                : candidates.length === 0 ? <p className="wb-list-empty">{t('groups.noCandidates', { query })}</p>
                : candidates.map((one) => (
                  <button key={one.id} type="button" className="wb-group-candidate" onClick={() => add(one)}>
                    <PlusIcon size={13} />
                    <span>{one.name}</span>
                    <span className="wb-row-meta">@{one.username}</span>
                  </button>
                ))}
            </div>
          ) : null}
        </div>
      ) : null}
      <div className="wb-member-list">
        {membersQuery.isPending ? <Spinner /> : members.map((one) => {
          const owner = one.id === group.createdBy
          return (
            <div className="wb-member" key={one.id}>
              <span className="wb-member-name">{one.name}</span>
              <span className="wb-member-meta">@{one.username}</span>
              {owner ? <span className="wb-member-role-note">{t('groups.owner')}</span>
                : mayManage ? (
                  <select className="wb-role-select" value={one.role} aria-label={t('groups.roleFor', { name: one.name })}
                    onChange={(event) => setRole(one, event.target.value as GroupMemberRole)}>
                    <option value="member">{t('groups.roleMember')}</option>
                    <option value="manager">{t('groups.roleManager')}</option>
                  </select>
                ) : <span className="wb-member-role-note">
                  {t(one.role === 'manager' ? 'groups.roleManager' : 'groups.roleMember')}
                </span>}
              {mayManage && !owner ? (
                <IconButton label={t('groups.removeMember', { name: one.name })} onClick={() => remove(one)}>
                  <TrashIcon size={13} />
                </IconButton>
              ) : null}
            </div>
          )
        })}
        {membersQuery.hasNextPage ? (
          <LoadMore fetching={membersQuery.isFetchingNextPage}
            onReach={() => void membersQuery.fetchNextPage()} />
        ) : null}
      </div>
      <p className="wb-field-hint">{mayManage ? t('groups.roleHint') : t('groups.readOnlyHint')}</p>
    </section>
  )
}
