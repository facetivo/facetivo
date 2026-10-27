import { useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@console/lib/api'
import type { Group, User } from '@console/types'
import { useAuth } from '@console/state/auth'
import { useI18n } from '@console/i18n'
import { Button, IconButton, Modal, Spinner } from '@console/components/ui'
import { PlusIcon, TrashIcon, UsersIcon } from '@console/components/icons'
import { PhoneMenuButton, useShell } from '../shell/Shell'

// Groups: the places work is shared into. A group owns pages, can be granted access to a
// connection or a dataset, and can be handed an agent — which is why the roster lives here, where
// the people who run one already are, and not in the console that governs the deployment.
export function GroupsPage() {
  const { t } = useI18n()
  const { groupId } = useParams()
  const navigate = useNavigate()
  const { user } = useAuth()
  const { toggleNav } = useShell()
  const client = useQueryClient()
  const [search, setSearch] = useState('')
  const [creating, setCreating] = useState(false)
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [saving, setSaving] = useState(false)
  const [failure, setFailure] = useState('')

  // A group is a place somebody names for their own work, so making one asks for the name and
  // nothing else — the creator is its first member and the one who decides who joins.
  const create = () => {
    setSaving(true)
    setFailure('')
    void api
      .createGroup({ name, description })
      .then(({ group }) => {
        setCreating(false)
        setName('')
        setDescription('')
        void client.invalidateQueries({ queryKey: ['groups'] })
        navigate(`/groups/${group.id}`)
      })
      .catch(() => setFailure(t('groups.nameTaken')))
      .finally(() => setSaving(false))
  }

  const mineQuery = useQuery({
    queryKey: ['groups', 'mine', search],
    queryFn: () => api.listGroups({ q: search, mine: '1', pageSize: 100 }),
  })
  const mine = mineQuery.data?.items ?? []
  const active: Group | null = groupId ? (mine.find((one) => one.id === groupId) ?? null) : null

  return (
    <>
      <div className="wb-panel">
        <div className="wb-section-head">
          <button
            type="button"
            className="wb-section-title"
            aria-expanded
            onClick={toggleNav}
          >
            <span>{t('groups.title')}</span>
          </button>
          <button
            type="button"
            className="ag-panel-new"
            aria-label={t('groups.new')}
            title={t('groups.new')}
            onClick={() => setCreating(true)}
          >
            <PlusIcon size={15} />
          </button>
        </div>
        <div className="wb-panel-search">
          <input
            className="wb-search-input"
            placeholder={t('groups.searchPlaceholder')}
            value={search}
            aria-label={t('groups.searchPlaceholder')}
            onChange={(event) => setSearch(event.target.value)}
          />
        </div>
        <div className="wb-panel-scroll">
          {mineQuery.isPending ? (
            <div className="wb-blank">
              <Spinner />
            </div>
          ) : mine.length === 0 ? (
            <div className="ag-list-empty">
              <p className="ag-list-empty-title">
                {search ? t('groups.emptyFilteredTitle') : t('groups.emptyTitle')}
              </p>
              {search ? null : (
                <Button
                  variant="secondary"
                  size="sm"
                  icon={<PlusIcon size={13} />}
                  onClick={() => setCreating(true)}
                >
                  {t('groups.new')}
                </Button>
              )}
            </div>
          ) : (
            mine.map((group) => (
              <div
                key={group.id}
                className={`doc-row${group.id === groupId ? ' doc-row-active' : ''}`}
              >
                <button
                  type="button"
                  className="doc-row-main"
                  onClick={() => navigate(`/groups/${group.id}`)}
                >
                  <UsersIcon size={15} />
                  <span className="doc-row-title">{group.name}</span>
                  <span className="wb-nav-row-meta">{group.memberCount}</span>
                </button>
              </div>
            ))
          )}
        </div>
      </div>
      <main className="wb-main">
        <PhoneMenuButton floating />
        {groupId && active ? (
          <GroupRoster group={active} viewerId={user?.id ?? null} />
        ) : (
          <div className="ag-empty-main">
            <span className="ag-empty-glyph">
              <UsersIcon size={26} />
            </span>
            <h1 className="ag-empty-title">{t('groups.landingTitle')}</h1>
            <p className="ag-empty-text">{t('groups.landingText')}</p>
            <Button
              variant="primary"
              icon={<PlusIcon size={14} />}
              onClick={() => setCreating(true)}
            >
              {t('groups.new')}
            </Button>
          </div>
        )}
      </main>
      <Modal
        open={creating}
        onClose={() => setCreating(false)}
        title={t('groups.create')}
        footer={
          <>
            <Button variant="secondary" onClick={() => setCreating(false)}>
              {t('common.cancel')}
            </Button>
            <Button variant="primary" loading={saving} disabled={!name.trim()} onClick={create}>
              {t('groups.create')}
            </Button>
          </>
        }
      >
        <label className="wb-field">
          <span className="wb-field-label">{t('groups.name')}</span>
          <input
            className="wb-search-input"
            value={name}
            placeholder={t('groups.namePlaceholder')}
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

// Who is in it, and — for the person who made it, or an administrator — who else should be.
function GroupRoster({ group, viewerId }: { group: Group; viewerId: string | null }) {
  const { t } = useI18n()
  const { can } = useAuth()
  const client = useQueryClient()
  const [query, setQuery] = useState('')

  const membersQuery = useQuery({
    queryKey: ['groups', group.id, 'members'],
    queryFn: () => api.groupMembers(group.id),
  })
  const members = membersQuery.data?.items ?? []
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
    <main className="wb-doc">
      <header className="wb-doc-head">
        <PhoneMenuButton />
        <UsersIcon size={17} />
        <h1 className="wb-doc-read-title">{group.name}</h1>
        <span className="wb-doc-state">{t(members.length === 1 ? 'groups.memberCountOne' : 'groups.memberCountOther', { count: members.length })}</span>
      </header>
      <div className="wb-doc-reading">
        <div className="wb-doc-reading-text">
          {group.description ? <p className="wb-doc-note">{group.description}</p> : null}
          {mayManage ? (
            <div className="wb-group-add">
              <input
                className="wb-search-input"
                placeholder={t('groups.addPlaceholder')}
                value={query}
                aria-label={t('groups.addPlaceholder')}
                onChange={(event) => setQuery(event.target.value)}
              />
              {query.trim() ? (
                <div className="wb-group-candidates">
                  {candidatesQuery.isPending ? (
                    <p className="wb-nav-empty">
                      <Spinner />
                    </p>
                  ) : candidates.length === 0 ? (
                    <p className="wb-nav-empty">{t('groups.noCandidates', { query })}</p>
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
                        <span className="wb-nav-row-meta">@{one.username}</span>
                      </button>
                    ))
                  )}
                </div>
              ) : null}
            </div>
          ) : null}
          <div className="ag-member-list">
            {membersQuery.isPending ? (
              <Spinner />
            ) : (
              members.map((one) => (
                <div className="ag-member" key={one.id}>
                  <span className="ag-member-name">{one.name}</span>
                  <span className="ag-member-meta">@{one.username}</span>
                  {mayManage && one.id !== group.createdBy ? (
                    <IconButton
                      label={t('groups.removeMember', { name: one.name })}
                      onClick={() => remove(one)}
                    >
                      <TrashIcon size={13} />
                    </IconButton>
                  ) : (
                    <span className="ag-member-meta">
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
    </main>
  )
}

export default GroupsPage
