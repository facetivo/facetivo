import { useEffect, useState } from 'react'
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { workbenchApi as api } from '@console/lib/api'
import type { GroupMemberRole, User } from '@console/types'
import { useI18n } from '@console/i18n'
import { press } from '@console/lib/analytics'
import { Button, Field, IconButton, Input, Spinner, Modal } from '@console/components/ui'
import { PlusIcon, TrashIcon } from '@console/components/icons'
import LoadMore from '../../components/LoadMore'
import { nextPage, useLoaded } from '../../paging'
import { useSpace } from '../../state/space'
import { PageHead, UnsavedDialog, useUnsavedNavigation } from '../shell/Pane'
import { GroupDataAdmission } from './GroupDataAdmission'

// A roster is read top to bottom; twenty at a time is enough to see who is here.
const ROSTER_PAGE = 20

// What this space is, and what it prefers.
//
// Members have their own page; these settings describe the work rather than its readers.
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
              {space.canEdit ? <GroupDataAdmission key={space.group.id + ':data'} groupId={space.group.id} /> : null}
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
  const navigation = useUnsavedNavigation(dirty)
  const readonly = !space.canEdit

  const save = async () => {
    if (readonly || saving) return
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
    <section className="wb-settings-section wb-space-profile">
      <div className="wb-settings-head">
        <h2 className="wb-settings-title">{t('spaces.settingsGroup')}</h2>
        <p className="wb-settings-hint">{t('spaces.settingsGroupHint')}</p>
      </div>
      <div className="wb-space-profile-fields">
        <Field label={t('groups.name')}><Input disabled={readonly || saving} value={name} onChange={(event) => setName(event.target.value)} /></Field>
        <Field label={t('spaces.description')}><Input disabled={readonly || saving} value={description} onChange={(event) => setDescription(event.target.value)} /></Field>
      </div>
      <label className="wb-field">
        <span className="wb-field-label">{t('spaces.notes')}</span>
        <textarea className="textarea" disabled={readonly || saving} rows={5} value={instructions}
          placeholder={t('spaces.notesPlaceholder')}
          onChange={(event) => setInstructions(event.target.value)} />
        <span className="wb-field-hint">{t('spaces.notesHint')}</span>
      </label>
      <div className="wb-settings-actions">
        <Button variant="primary" loading={saving} disabled={readonly || !dirty || saving || !name.trim()} onClick={save}>
          {t('common.saveChanges')}
        </Button>
        {saved && !dirty ? <span className="wb-settings-note" role="status">{t('spaces.settingsSaved')}</span> : null}
        {failure ? <span className="wb-settings-error" role="alert">{failure}</span> : null}
      </div>
      <UnsavedDialog navigation={navigation} />
    </section>
  )
}

// The people entry in the global header opens this space's roster.
export function SpacePeoplePage() {
  const { t } = useI18n()
  const space = useSpace()
  return <main className="wb-main">
    <PageHead><h1 className="wb-page-title">{t('spaces.people')} · {space.group?.name ?? t('spaces.personal')}</h1></PageHead>
    <div className="wb-view"><div className="content"><div className="wb-settings">{space.group ? <PeoplePanel key={space.key} /> : <p>{t('spaces.personalSettingsHint')}</p>}</div></div></div>
  </main>
}

function PeoplePanel() {
  const { t } = useI18n()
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
  const mayManage = space.canManage
  const [failure, setFailure] = useState('')
  const [pending, setPending] = useState<string | null>(null)
  const [removing, setRemoving] = useState<User | null>(null)
  const { errorText } = useI18n()

  // Only while somebody is looking for one: the directory is not something to draw by default.
  const candidatesQuery = useQuery({
    queryKey: ['users', 'group-add', query],
    queryFn: () => api.listUsers({ q: query, pageSize: 6 }),
    enabled: mayManage && query.trim().length > 0,
  })
  const here = new Set(members.map((one) => one.id))
  const candidates = (candidatesQuery.data?.items ?? []).filter((one) => !here.has(one.id))

  const mutate = async (id: string, run: () => Promise<void>) => {
    if (pending) return
    setPending(id)
    setFailure('')
    try { await run(); await client.invalidateQueries({ queryKey: ['groups'] }); setRemoving(null); setQuery('') }
    catch (error) { setFailure(errorText(error)) }
    finally { setPending(null) }
  }
  const add = (one: User) => { press('member.invite'); void mutate(one.id, () => api.addGroupMember(group.id, one.id)) }
  const setRole = (one: User, role: GroupMemberRole) => { void mutate(one.id, () => api.setGroupMemberRole(group.id, one.id, role)) }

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
                  <button key={one.id} type="button" className="wb-group-candidate" disabled={Boolean(pending)} onClick={() => add(one)}>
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
                  <select className="wb-role-select" disabled={Boolean(pending)} value={one.role} aria-label={t('groups.roleFor', { name: one.name })}
                    onChange={(event) => setRole(one, event.target.value as GroupMemberRole)}>
                    <option value="member">{t('groups.roleMember')}</option>
                    <option value="manager">{t('groups.roleManager')}</option>
                  </select>
                ) : <span className="wb-member-role-note">
                  {t(one.role === 'manager' ? 'groups.roleManager' : 'groups.roleMember')}
                </span>}
              {mayManage && !owner ? (
                <IconButton label={t('groups.removeMember', { name: one.name })} disabled={Boolean(pending)} onClick={() => setRemoving(one)}>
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
      {membersQuery.isError ? <><p className="field-error" role="alert">{errorText(membersQuery.error)}</p><Button onClick={() => void membersQuery.refetch()}>{t('common.retry')}</Button></> : null}
      {failure ? <p className="field-error" role="alert">{failure}</p> : null}
      <Modal open={Boolean(removing)} onClose={() => { if (!pending) setRemoving(null) }} title={t('common.delete')} size="sm"
        footer={<><Button disabled={Boolean(pending)} onClick={() => setRemoving(null)}>{t('common.cancel')}</Button><Button variant="danger" loading={Boolean(pending)} onClick={() => { if (removing) void mutate(removing.id, () => api.removeGroupMember(group.id, removing.id)) }}>{t('common.delete')}</Button></>}>
        <p>{removing?.name} · {group.name}</p>{failure ? <p className="field-error" role="alert">{failure}</p> : null}
      </Modal>
      <p className="wb-field-hint">{mayManage ? t('groups.roleHint') : t('groups.readOnlyHint')}</p>
    </section>
  )
}
