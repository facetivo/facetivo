import { useEffect, useState } from 'react'
import { useInfiniteQuery, useQueryClient } from '@tanstack/react-query'
import { Avatar, Button, Field, Input, Modal, Tabs } from '@console/components/ui'
import { PlusIcon, TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { ApiError, adminApi as api } from '@console/lib/api'
import { useToast } from '@console/state/toast'
import type { Group, UpdateGroupPayload, User } from '@console/types'
import { AdminLoadError, AdminLoading } from '../AdminQueryFeedback'
import { useDraftDismissal } from '../useDraftDismissal'

type Tab = 'members' | 'details'

const nextPage = (page: { page: number; pageSize: number; total: number }) =>
  page.page * page.pageSize < page.total ? page.page + 1 : undefined

export function GroupDialog({
  open,
  group,
  onClose,
}: {
  open: boolean
  group: Group | null
  onClose: () => void
}) {
  const { t, errorText } = useI18n()
  const { push } = useToast()
  const queryClient = useQueryClient()

  const [tab, setTab] = useState<Tab>('details')
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [everyone, setEveryone] = useState(false)
  const [instructions, setInstructions] = useState('')
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)

  const [addSearch, setAddSearch] = useState('')
  const [debounced, setDebounced] = useState('')
  const [pendingAdds, setPendingAdds] = useState<User[]>([])
  const [pendingRemoves, setPendingRemoves] = useState<Set<string>>(new Set())

  useEffect(() => {
    if (!open) return
    // Clicking a group is a question about who is in it, so members opens first;
    // a new group has no members yet and starts on the fields instead.
    setTab(group ? 'members' : 'details')
    setName(group?.name ?? '')
    setDescription(group?.description ?? '')
    setEveryone(group?.everyone ?? false)
    setInstructions(group?.instructions ?? '')
    setError('')
    setAddSearch('')
    setDebounced('')
    setPendingAdds([])
    setPendingRemoves(new Set())
    setSaving(false)
  }, [open, group])

  useEffect(() => {
    const timer = window.setTimeout(() => setDebounced(addSearch.trim()), 240)
    return () => window.clearTimeout(timer)
  }, [addSearch])

  const membersQuery = useInfiniteQuery({
    queryKey: ['group-members', group?.id],
    queryFn: ({ pageParam }) => api.groupMembers(group!.id, { page: pageParam, pageSize: 30 }),
    enabled: open && tab === 'members' && Boolean(group),
    initialPageParam: 1, getNextPageParam: nextPage,
  })

  const candidates = useInfiniteQuery({
    queryKey: ['users', 'group-member-candidates', group?.id, debounced],
    queryFn: ({ pageParam }) => api.listUsers({ q: debounced, page: pageParam, pageSize: 8, excludeGroupId: group!.id }),
    enabled: open && tab === 'members' && Boolean(group) && debounced.length > 0,
    initialPageParam: 1, getNextPageParam: nextPage,
  })

  const members = membersQuery.data?.pages.flatMap((page) => page.items) ?? []
  const takenIds = new Set([
    ...members.map((member) => member.id),
    ...pendingAdds.map((user) => user.id),
  ])
  const suggestions = (candidates.data?.pages.flatMap((page) => page.items) ?? []).filter((user) => !takenIds.has(user.id))

  const detailsDirty =
    name.trim() !== (group?.name ?? '') ||
    description.trim() !== (group?.description ?? '') ||
    everyone !== (group?.everyone ?? false) ||
    instructions.trim() !== (group?.instructions ?? '')
  const membersDirty = pendingAdds.length > 0 || pendingRemoves.size > 0
  const dismissal = useDraftDismissal(open && (detailsDirty || membersDirty), saving, onClose)
  const canSave = name.trim().length > 0 && (!group || detailsDirty || membersDirty)

  const nameIssue = Array.from(name.trim()).length > 60 ? t('validation.maxLength', { count: 60 }) : undefined
  const descriptionIssue = Array.from(description.trim()).length > 200 ? t('validation.maxLength', { count: 200 }) : undefined

  const save = async () => {
    if (!name.trim() || nameIssue || descriptionIssue) {
      setError(!name.trim() ? t('access.nameRequired') : nameIssue ?? '')
      setTab('details')
      return
    }
    setError('')
    setSaving(true)
    try {
      if (!group) {
        const created = await api.createGroup({
          name: name.trim(),
          description: description.trim(),
          everyone,
        })
        push('success', t('access.groupCreated'), created.group.name)
      } else {
        if (detailsDirty) {
          const payload: UpdateGroupPayload = { expectedVersion: group.version }
          if (name.trim() !== group.name) payload.name = name.trim()
          if (description.trim() !== group.description) payload.description = description.trim()
          if (everyone !== group.everyone) payload.everyone = everyone
          if (instructions.trim() !== group.instructions) payload.instructions = instructions.trim()
          await api.updateGroup(group.id, payload)
        }
        await Promise.all([
          ...pendingAdds.map((user) => api.addGroupMember(group.id, user.id)),
          ...[...pendingRemoves].map((userId) => api.removeGroupMember(group.id, userId)),
        ])
        push('success', t('access.groupUpdated'), name.trim())
      }
      queryClient.invalidateQueries({ queryKey: ['groups'] })
      queryClient.invalidateQueries({ queryKey: ['group-members'] })
      queryClient.invalidateQueries({ queryKey: ['overview'] })
      onClose()
    } catch (err) {
      setError(err instanceof ApiError ? errorText(err) : t('access.saveFailed'))
    } finally {
      setSaving(false)
    }
  }

  return (<>
    <Modal
      open={open}
      busy={saving}
      onClose={dismissal.requestClose}
      size="lg"
      title={group ? t('access.editGroup') : t('access.createGroup')}
      description={group ? group.name : undefined}
      footer={
        <>
          <Button variant="ghost" onClick={dismissal.requestClose} disabled={saving}>
            {t('common.cancel')}
          </Button>
          <Button variant="primary" loading={saving} disabled={!canSave || Boolean(nameIssue || descriptionIssue)} onClick={save}>
            {group ? t('common.saveChanges') : t('groups.create')}
          </Button>
        </>
      }
    >
      <div className="dialog-stack">
        {group ? (
          <Tabs
            value={tab}
            onChange={(value) => setTab(value)}
            label={t('access.editGroup')}
            items={[
              { value: 'members', label: t('access.tabMembers') },
              { value: 'details', label: t('access.tabDetails') },
            ]}
          />
        ) : null}

        {tab === 'details' ? (
          <>
            <Field label={t('access.groupName')} htmlFor="access-group-name" error={error || undefined} validation={nameIssue}>
              <Input
                id="access-group-name" required
                value={name}
                placeholder={t('access.groupNamePlaceholder')}
                invalid={Boolean(error)}
                onChange={(event) => setName(event.target.value)}
                autoComplete="off"
              />
            </Field>
            <Field label={t('access.groupDesc')} htmlFor="access-group-desc" validation={descriptionIssue}>
              <Input
                id="access-group-desc"
                value={description}
                placeholder={t('access.groupDescPlaceholder')}
                onChange={(event) => setDescription(event.target.value)}
                autoComplete="off"
              />
            </Field>
            {/* The space's section of the prompt: what this team works by, said once for the space
                rather than in every thread answered in it. */}
            <Field label={t('access.instructions')} htmlFor="access-group-instructions"
              help={t('access.instructionsHint')}>
              <textarea
                id="access-group-instructions"
                className="textarea"
                rows={5}
                value={instructions}
                placeholder={t('access.instructionsPlaceholder')}
                onChange={(event) => setInstructions(event.target.value)}
              />
            </Field>
            <Field label={t('access.everyone')} hint={t('access.everyoneHint')}>
              <label className="cell-row">
                <input
                  type="checkbox"
                  className="flag-box"
                  checked={everyone}
                  onChange={(event) => setEveryone(event.target.checked)}
                />
                <span className="cell-static">{t('access.everyoneLabel')}</span>
              </label>
            </Field>
          </>
        ) : null}

        {tab === 'members' && group ? (
          <>
            <div className="search-box">
              <input
                className="search-input"
                placeholder={t('access.addMember')}
                value={addSearch}
                onChange={(event) => setAddSearch(event.target.value)}
                aria-label={t('access.addMember')}
              />
            </div>

            {debounced && addSearch.trim() === debounced ? (
              <div className="access-list">
                {candidates.isPending ? (
                  <p className="field-hint">{t('access.searching')}</p>
                ) : suggestions.length === 0 && !candidates.hasNextPage ? (
                  <p className="field-hint">{t('groups.noCandidates', { query: debounced })}</p>
                ) : (
                  suggestions.map((user) => (
                    <button
                      key={user.id}
                      type="button"
                      className="access-pick"
                      onClick={() => {
                        setPendingAdds((current) => [...current, user])
                        setAddSearch('')
                        setDebounced('')
                      }}
                    >
                      <Avatar name={user.name} size={22} />
                      <span className="access-pick-name">{user.name}</span>
                      <span className="cell-handle">@{user.username}</span>
                      <PlusIcon size={13} />
                    </button>
                  ))
                )}
                {candidates.hasNextPage ? <Button type="button" size="sm" loading={candidates.isFetchingNextPage}
                  onClick={() => void candidates.fetchNextPage({ cancelRefetch: false })}>{t('common.loadMore')}</Button> : null}
              </div>
            ) : null}

            {pendingAdds.length > 0 ? (
              <div>
                <p className="field-hint">
                  {t('access.pendingAdditions', { count: pendingAdds.length })}
                </p>
                <div className="member-list-box">
                  {pendingAdds.map((user) => (
                    <div className="member-list-row" key={user.id}>
                      <div className="member-list-identity">
                        <Avatar name={user.name} size={22} />
                        <div className="member-list-text">
                          <span className="member-list-name">{user.name}</span>
                          <span className="member-list-meta">@{user.username}</span>
                        </div>
                      </div>
                      <button
                        type="button"
                        className="icon-btn"
                        aria-label={`${t('common.cancel')} ${user.name}`}
                        onClick={() =>
                          setPendingAdds((current) => current.filter((item) => item.id !== user.id))
                        }
                      >
                        <TrashIcon size={14} />
                      </button>
                    </div>
                  ))}
                </div>
              </div>
            ) : null}

            {membersQuery.isPending ? <AdminLoading /> : membersQuery.isError && !membersQuery.data ? (
              <AdminLoadError error={membersQuery.error} retrying={membersQuery.isFetching}
                retry={() => void membersQuery.refetch()} />
            ) : members.length === 0 ? (
              <p className="field-hint">{t('access.noMembers')}</p>
            ) : (
              <div>
                <div className="member-list-box">
                  {members.map((member) => {
                    const staged = pendingRemoves.has(member.id)
                    return (
                      <div
                        className={`member-list-row${staged ? ' member-list-row-staged' : ''}`}
                        key={member.id}
                      >
                        <div className="member-list-identity">
                          <Avatar name={member.name} size={22} />
                          <div className="member-list-text">
                            <span className="member-list-name">{member.name}</span>
                            <span className="member-list-meta">
                              {member.email || `@${member.username}`}
                            </span>
                          </div>
                        </div>
                        {!staged ? (
                          <button
                            type="button"
                            className="icon-btn"
                            aria-label={t('access.removeMember', { name: member.name })}
                            onClick={() =>
                              setPendingRemoves((current) => new Set(current).add(member.id))
                            }
                          >
                            <TrashIcon size={14} />
                          </button>
                        ) : (
                          <button
                            type="button"
                            className="link-quiet"
                            onClick={() =>
                              setPendingRemoves((current) => {
                                const next = new Set(current)
                                next.delete(member.id)
                                return next
                              })
                            }
                          >
                            {t('common.cancel')}
                          </button>
                        )}
                      </div>
                    )
                  })}
                </div>
                {membersQuery.isFetchNextPageError ? <AdminLoadError error={membersQuery.error} retrying={membersQuery.isFetchingNextPage}
                  retry={() => void membersQuery.fetchNextPage({ cancelRefetch: false })} />
                  : membersQuery.hasNextPage ? <Button type="button" size="sm" loading={membersQuery.isFetchingNextPage}
                  onClick={() => void membersQuery.fetchNextPage({ cancelRefetch: false })}>{t('common.loadMore')}</Button> : null}
              </div>
            )}

            {pendingRemoves.size > 0 ? (
              <p className="field-hint">
                {t('access.pendingRemovals', { count: pendingRemoves.size })}
              </p>
            ) : null}
          </>
        ) : null}
      </div>
    </Modal>
    {dismissal.confirmation}
  </>)
}
