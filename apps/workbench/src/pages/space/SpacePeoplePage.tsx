import { useRef, useState } from 'react'
import { useInfiniteQuery, useQueryClient } from '@tanstack/react-query'
import { workbenchApi as api } from '@console/lib/api'
import type { Group, GroupMemberRole, User } from '@console/types'
import { useI18n } from '@console/i18n'
import { press } from '@console/lib/analytics'
import { Avatar, Button, IconButton, Modal, Select, Spinner } from '@console/components/ui'
import { PlusIcon, SearchIcon, TrashIcon, UserPlusIcon } from '@console/components/icons'
import { nextPage, useDirectoryQuery, useLoaded } from '../../paging'
import { useSpace } from '../../state/space'
import { PageHead, PanelSearch } from '../shell/Pane'
import { DirectoryToolbar } from '../../components/ResourceDirectory'
import './space-people.css'

export default function SpacePeoplePage() {
  const { t } = useI18n()
  const { group, canManage } = useSpace()
  if (group) return <Roster key={group.id} group={group} mayManage={canManage} />

  return <main className="wb-main">
    <PageHead variant="page"><h1 className="wb-page-title">{t('spaces.people')}</h1></PageHead>
    <div className="wb-view"><div className="wb-settings"><p>{t('spaces.personalSettingsHint')}</p></div></div>
  </main>
}

function MemberIdentity({ user }: { user: User }) {
  return <span className="wb-member-identity" title={`${user.name} · @${user.username}`}>
    <Avatar name={user.name || user.username} size={26} plain />
    <span className="wb-member-name">{user.name || user.username}</span>
    {user.name && user.name !== user.username ? <span className="wb-member-meta">@{user.username}</span> : null}
  </span>
}

function Roster({ group, mayManage }: { group: Group; mayManage: boolean }) {
  const { t, errorText } = useI18n()
  const client = useQueryClient()
  const [search, setSearch] = useState('')
  const [adding, setAdding] = useState(false)
  const [removing, setRemoving] = useState<User | null>(null)
  const [saving, setSaving] = useState(false)
  const savingNow = useRef(false)
  const [roleError, setRoleError] = useState('')
  const [removeError, setRemoveError] = useState('')
  const [status, setStatus] = useState('')
  const query = useDirectoryQuery(search)
  const roster = useInfiniteQuery({
    queryKey: ['groups', group.id, 'members', query],
    queryFn: ({ pageParam }) => api.groupMembers(group.id, { q: query || undefined, page: pageParam, pageSize: 20 }),
    initialPageParam: 1,
    getNextPageParam: nextPage,
  })
  const members = useLoaded(roster.data)
  const total = roster.data?.pages[0]?.total ?? 0

  const updateMembers = async (run: () => Promise<void>) => {
    if (savingNow.current) return false
    savingNow.current = true
    setSaving(true)
    setStatus('')
    try {
      await run()
      await client.invalidateQueries({ queryKey: ['groups'] })
      return true
    } finally {
      savingNow.current = false
      setSaving(false)
    }
  }

  const setRole = async (user: User, role: GroupMemberRole) => {
    setRoleError('')
    try {
      await updateMembers(() => api.setGroupMemberRole(group.id, user.id, role))
    } catch (error) {
      setRoleError(errorText(error))
    }
  }

  const removeMember = async (user: User) => {
    setRemoveError('')
    try {
      if (await updateMembers(() => api.removeGroupMember(group.id, user.id))) {
        setRemoving(null)
        setStatus(t('groups.memberRemoved', { name: user.name }))
      }
    } catch (error) {
      setRemoveError(errorText(error))
    }
  }

  return <main className="wb-main wb-people-page" data-directory-index>
    <PageHead variant="page" action={mayManage
      ? <Button size="sm" variant="primary" iconLabel={t('groups.addMember')} icon={<UserPlusIcon size={17} />} onClick={() => setAdding(true)} />
      : null}>
      <h1 className="wb-page-title">{t('spaces.people')}</h1>
    </PageHead>
    <div className="wb-view">
      <section className="resource-directory wb-roster" aria-label={t('groups.members')} aria-busy={roster.isPending}>
        <DirectoryToolbar value={search} onChange={setSearch} placeholder={t('groups.searchMembers')}
          controls={roster.data || !mayManage ? <div className="wb-roster-summary" role="status">
            {roster.data ? <span>{t(total === 1 ? 'groups.memberCountOne' : 'groups.memberCountOther', { count: total })}</span> : null}
            {!mayManage ? <span>{t('groups.readOnly')}</span> : null}
          </div> : null} />
        {status ? <p className="wb-visually-hidden" role="status">{status}</p> : null}
        {roleError ? <p className="field-error" role="alert">{roleError}</p> : null}
        <table className="wb-member-list">
          <thead><tr>
            <th scope="col">{t('users.colUser')}</th>
            <th scope="col" className="wb-member-role">{t('users.colRole')}</th>
            {mayManage ? <th scope="col" className="wb-member-action"><span className="wb-visually-hidden">{t('common.actions')}</span></th> : null}
          </tr></thead>
          <tbody>{members.map((user) => {
            const owner = user.id === group.createdBy
            return <tr className="wb-member" key={user.id}>
              <td><MemberIdentity user={user} /></td>
              <td className="wb-member-role">
                {mayManage && !owner ? <Select disabled={saving} value={user.role}
                  aria-label={t('groups.roleFor', { name: user.name })}
                  onChange={(event) => void setRole(user, event.target.value as GroupMemberRole)}>
                  <option value="member">{t('groups.roleMember')}</option>
                  <option value="manager">{t('groups.roleManager')}</option>
                </Select> : <span className="wb-member-role-note">
                  {t(owner ? 'groups.owner' : user.role === 'manager' ? 'groups.roleManager' : 'groups.roleMember')}
                </span>}
              </td>
              {mayManage ? <td className="wb-member-action">{!owner ? (
                <IconButton label={t('groups.removeMember', { name: user.name })} disabled={saving}
                  onClick={() => { setRemoveError(''); setRemoving(user) }}><TrashIcon size={14} /></IconButton>
              ) : null}</td> : null}
            </tr>
          })}</tbody>
        </table>
        {roster.isPending ? <div className="wb-roster-notice" role="status"><Spinner /></div> : null}
        {roster.isError ? <div className="wb-roster-notice" role="alert">
          {errorText(roster.error)} <Button size="sm" onClick={() => void roster.refetch()}>{t('common.retry')}</Button>
        </div> : null}
        {roster.isSuccess && !members.length ? <p className="wb-roster-notice" role="status">
          {t(query ? 'common.nothingMatches' : 'groups.noMembers')}
        </p> : null}
        {roster.hasNextPage && !roster.isError ? <div className="wb-roster-notice">
          <Button size="sm" loading={roster.isFetchingNextPage} onClick={() => void roster.fetchNextPage()}>{t('common.loadMore')}</Button>
        </div> : null}
      </section>
    </div>
    {adding && mayManage ? <AddMemberDialog group={group} saving={saving} onClose={() => setAdding(false)}
      onAdd={async (user) => {
        press('member.invite')
        if (await updateMembers(() => api.addGroupMember(group.id, user.id))) {
          setSearch('')
          setAdding(false)
          setStatus(t('groups.memberAdded', { name: user.name }))
        }
      }} /> : null}
    <Modal open={Boolean(removing)} busy={saving} onClose={() => { if (!saving) setRemoving(null) }}
      title={t('groups.removeTitle')} description={removing ? t('groups.removeDescription', { name: removing.name, group: group.name }) : undefined} size="sm"
      footer={<><Button disabled={saving} onClick={() => setRemoving(null)}>{t('common.cancel')}</Button>
        <Button variant="danger" loading={saving} onClick={() => { if (removing) void removeMember(removing) }}>{t('groups.removeAction')}</Button></>}>
      {removeError ? <p className="field-error" role="alert">{removeError}</p> : null}
    </Modal>
  </main>
}

function AddMemberDialog({ group, saving, onClose, onAdd }: {
  group: Group
  saving: boolean
  onClose: () => void
  onAdd: (user: User) => Promise<void>
}) {
  const { t, errorText } = useI18n()
  const inputRef = useRef<HTMLInputElement>(null)
  const [search, setSearch] = useState('')
  const [error, setError] = useState('')
  const query = useDirectoryQuery(search)
  const searching = search.trim() !== query
  const candidates = useInfiniteQuery({
    queryKey: ['groups', group.id, 'member-candidates', query],
    queryFn: ({ pageParam }) => api.listUsers({ q: query, excludeGroupId: group.id, page: pageParam, pageSize: 10, sort: 'name', order: 'asc' }),
    initialPageParam: 1,
    getNextPageParam: nextPage,
    enabled: Boolean(query) && !searching,
  })
  const accounts = useLoaded(candidates.data)
  return <Modal open busy={saving} size="sm" initialFocusRef={inputRef} title={t('groups.addMember')} onClose={onClose}>
    <div className="wb-roster-add">
      <PanelSearch value={search} onChange={(value) => { setError(''); setSearch(value) }} inputRef={inputRef} label={t('groups.addLabel')}
        placeholder={t('groups.addPlaceholder')} icon={<SearchIcon size={15} />} />
      {error ? <p className="field-error" role="alert">{error}</p> : null}
      {search.trim() ? (
        searching || candidates.isPending ? <p className="wb-roster-notice" role="status">{t('groups.searching')}</p>
          : <>
            {accounts.length ? <ul className="wb-roster-candidates">
              {accounts.map((user) => <li key={user.id}>
                <MemberIdentity user={user} />
                <Button size="sm" iconLabel={t('groups.addNamed', { name: user.name })} icon={<PlusIcon size={16} />} disabled={saving} onClick={() => {
                  setError('')
                  void onAdd(user).catch((failure) => setError(errorText(failure)))
                }} />
              </li>)}
            </ul> : candidates.isSuccess ? <p className="wb-roster-notice" role="status">{t('groups.noCandidates', { query })}</p> : null}
            {candidates.isError ? <div className="wb-roster-notice" role="alert">
              {errorText(candidates.error)} <Button size="sm" onClick={() => void candidates.refetch()}>{t('common.retry')}</Button>
            </div> : null}
            {candidates.hasNextPage && !candidates.isError ? <Button size="sm" disabled={saving} loading={candidates.isFetchingNextPage}
              onClick={() => void candidates.fetchNextPage()}>{t('common.loadMore')}</Button> : null}
          </>
      ) : null}
    </div>
  </Modal>
}
