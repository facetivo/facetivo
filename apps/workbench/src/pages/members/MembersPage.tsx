import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@console/lib/api'
import type { Group, User } from '@console/types'
import { useAuth } from '@console/state/auth'
import { useI18n } from '@console/i18n'
import { IconButton, Spinner } from '@console/components/ui'
import { PlusIcon, TrashIcon, UsersIcon } from '@console/components/icons'
import { useSpace } from '../../state/space'

// Who else is in this space. It is a page of the space rather than a page about groups: the list of
// spaces is the switcher, and once you are in one the only question left is who you are in it with.
export function MembersPage() {
  const { t } = useI18n()
  const space = useSpace()

  if (!space.group) {
    return (
      <main className="wb-main">
        <div className="ag-empty-main">
          <span className="ag-empty-glyph">
            <UsersIcon size={26} />
          </span>
          <h1 className="ag-empty-title">{t('spaces.personal')}</h1>
          <p className="ag-empty-text">{t('spaces.personalHint')}</p>
        </div>
      </main>
    )
  }

  return (
    <main className="wb-doc">
      <GroupRoster group={space.group} />
    </main>
  )
}

// Who is in it, and — for the person who made it, or an administrator — who else should be.
function GroupRoster({ group }: { group: Group }) {
  const { t } = useI18n()
  const { can, user } = useAuth()
  const client = useQueryClient()
  const [query, setQuery] = useState('')

  const membersQuery = useQuery({
    queryKey: ['groups', group.id, 'members'],
    queryFn: () => api.groupMembers(group.id),
  })
  const members = membersQuery.data?.items ?? []
  const viewerId = user?.id ?? null
  const mayManage = (group.createdBy && group.createdBy === viewerId) || can('platform:groups:members')

  // Only while somebody is looking for one: the directory is not something to draw by default.
  const candidatesQuery = useQuery({
    queryKey: ['users', 'group-add', query],
    queryFn: () => api.listUsers({ q: query, pageSize: 6 }),
    enabled: mayManage && query.trim().length > 0,
  })
  const here = new Set(members.map((one) => one.id))
  const candidates = (candidatesQuery.data?.items ?? []).filter((one) => !here.has(one.id))

  const add = (one: User) =>
    void api.addGroupMember(group.id, one.id).then(() => {
      setQuery('')
      void client.invalidateQueries({ queryKey: ['groups'] })
    })
  const remove = (one: User) =>
    void api.removeGroupMember(group.id, one.id).then(() => {
      void client.invalidateQueries({ queryKey: ['groups'] })
    })

  return (
    <>
      <header className="wb-doc-head">
        <UsersIcon size={17} />
        <h1 className="wb-doc-read-title">{group.name}</h1>
        <span className="wb-doc-state">
          {t(members.length === 1 ? 'groups.memberCountOne' : 'groups.memberCountOther', {
            count: members.length,
          })}
        </span>
      </header>
      <div className="wb-doc-reading">
        <div className="wb-doc-reading-text">
          {group.description ? <p className="wb-doc-note">{group.description}</p> : null}
          {mayManage ? (
            <div className="wb-group-add">
              <label className="wb-search">
                <input
                  placeholder={t('groups.addPlaceholder')}
                  value={query}
                  aria-label={t('groups.addPlaceholder')}
                  onChange={(event) => setQuery(event.target.value)}
                />
              </label>
              {query.trim() ? (
                <div className="wb-group-candidates">
                  {candidatesQuery.isPending ? (
                    <p className="wb-list-empty">
                      <Spinner />
                    </p>
                  ) : candidates.length === 0 ? (
                    <p className="wb-list-empty">{t('groups.noCandidates', { query })}</p>
                  ) : (
                    candidates.map((one) => (
                      <button
                        key={one.id}
                        type="button"
                        className="wb-group-candidate"
                        onClick={() => add(one)}
                      >
                        <PlusIcon size={13} />
                        <span>{one.name}</span>
                        <span className="wb-row-meta">@{one.username}</span>
                      </button>
                    ))
                  )}
                </div>
              ) : null}
            </div>
          ) : null}
          <div className="wb-member-list">
            {membersQuery.isPending ? (
              <Spinner />
            ) : (
              members.map((one) => (
                <div className="wb-member" key={one.id}>
                  <span className="wb-member-name">{one.name}</span>
                  <span className="wb-member-meta">@{one.username}</span>
                  {mayManage && one.id !== group.createdBy ? (
                    <IconButton
                      label={t('groups.removeMember', { name: one.name })}
                      onClick={() => remove(one)}
                    >
                      <TrashIcon size={13} />
                    </IconButton>
                  ) : (
                    <span className="wb-member-meta">
                      {one.id === group.createdBy ? t('groups.owner') : ''}
                    </span>
                  )}
                </div>
              ))
            )}
          </div>
          {!mayManage ? <p className="wb-doc-note">{t('groups.readOnlyHint')}</p> : null}
        </div>
      </div>
    </>
  )
}

export default MembersPage
