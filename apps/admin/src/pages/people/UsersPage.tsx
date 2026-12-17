import { useCallback, useEffect, useRef, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useLocation, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { ClearFilters, ResourceCreate, ResourceSearch, SortHeader } from '../../components/ResourceList'
import { UserDrawer } from '../../components/UserDrawer'
import {
  Avatar,
  Button,
  DeleteTrigger,
  EmptyState,
  Field,
  Input,
  IconButton,
  Modal,
  Pagination,
  Select,
  Spinner,
  StatusBadge,
  TableSkeleton,
} from '@console/components/ui'
import { RoleBadge } from '../../components/RoleBadge'
import { roleText } from '../../state/roles'
import { KeyIcon, PulseIcon } from '@console/components/icons'
import { useIconHint } from '@console/components/IconHints'
import { useI18n } from '@console/i18n'
import { ApiError, adminApi as api } from '@console/lib/api'
import { passwordProblem } from '@console/lib/validation'
import { useAuth } from '@console/state/auth'
import { useToast } from '@console/state/toast'
import type { CreateUserPayload, UpdateUserPayload, User } from '@console/types'
import './users.css'

const PAGE_SIZE = 20

interface AccountFilters {
  search: string
  roleFilter: string
  statusFilter: string
  page: number
  sort: string
  order: 'asc' | 'desc'
}

const defaultFilters: AccountFilters = {
  search: '', roleFilter: 'all', statusFilter: 'all', page: 1, sort: 'created_at', order: 'desc',
}

export function UsersPage() {
  const { user: actor, applyUser, can, config } = useAuth()
  const { push } = useToast()
  const { t, date, dateTime, relative, errorText, locale } = useI18n()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const location = useLocation()
  const [searchParams] = useSearchParams()
  const routeUserId = useParams().userId
  // A password can only be handed out where a password is how people get in.
  const mayReset = config?.mode === 'standalone' && can('platform:users:update')
  const mayDelete = can('platform:users:delete')
  const mayInspect = can('analytics:people')
  const insightHint = useIconHint(t('nav.insights'))
  const actions = Number(mayInspect) + Number(mayReset) + Number(mayDelete)
  // Keep applied filters on this history entry. Browser Back and the report's
  // return link can both restore the list without adding a username to the URL.
  const accounts: AccountFilters = location.state?.accounts ?? defaultFilters
  const { search: debouncedSearch, roleFilter, statusFilter, page, sort, order } = accounts
  const [search, setSearch] = useState(debouncedSearch)
  const roleSelect = useRef<HTMLSelectElement>(null)
  const update = useCallback((patch: Partial<AccountFilters>) => {
    navigate({ search: location.search, hash: location.hash }, {
      replace: true, state: { ...location.state, accounts: { ...accounts, page: 1, ...patch } },
    })
  }, [accounts, location.search, location.hash, location.state, navigate])

  const creating = !routeUserId && searchParams.get('new') === '1'
  const [deleteTarget, setDeleteTarget] = useState<User | null>(null)
  const [resetTarget, setResetTarget] = useState<User | null>(null)
  const [newPassword, setNewPassword] = useState('')
  const passwordIssue = newPassword ? passwordProblem(newPassword) : undefined

  useEffect(() => {
    if (search.trim() === debouncedSearch) return
    const timer = window.setTimeout(() => {
      update({ search: search.trim() })
    }, 280)
    return () => window.clearTimeout(timer)
  }, [search, debouncedSearch, update])

  const usersQuery = useQuery({
    queryKey: ['users', { debouncedSearch, roleFilter, statusFilter, page, sort, order }],
    queryFn: () =>
      api.listUsers({
        q: debouncedSearch || undefined,
        role: roleFilter,
        status: statusFilter,
        page,
        pageSize: PAGE_SIZE,
        sort,
        order,
      }),
    placeholderData: keepPreviousData,
  })

  const rolesQuery = useQuery({ queryKey: ['roles'], queryFn: api.roles })

  const routeUser = useQuery({
    queryKey: ['user', routeUserId],
    queryFn: () => api.getUser(routeUserId!),
    enabled: Boolean(routeUserId),
  })

  const editing = routeUserId ? routeUser.data?.user : undefined

  const userPath = (id: string) => `/users/${encodeURIComponent(id)}${location.search}${location.hash}`
  const openCreate = () => {
    const params = new URLSearchParams(searchParams)
    params.set('new', '1')
    navigate({ pathname: '/users', search: params.toString(), hash: location.hash }, { state: { accounts } })
  }
  const closeDrawer = () => {
    const params = new URLSearchParams(searchParams)
    params.delete('new')
    navigate({ pathname: '/users', search: params.toString(), hash: location.hash }, { replace: true, state: { accounts } })
  }

  const invalidate = () => {
    queryClient.invalidateQueries({ queryKey: ['users'] })
    queryClient.invalidateQueries({ queryKey: ['overview'] })
    queryClient.invalidateQueries({ queryKey: ['roles'] })
  }

  const createMutation = useMutation({
    mutationFn: api.createUser,
    onSuccess: (result) => {
      push('success', t('users.createdToast'), `@${result.user.username}`)
      invalidate()
      closeDrawer()
    },
  })

  const updateMutation = useMutation({
    mutationFn: ({ id, payload }: { id: string; payload: UpdateUserPayload }) =>
      api.updateUser(id, payload),
    onSuccess: (result) => {
      push('success', t('users.savedToast'), `@${result.user.username}`)
      if (actor && result.user.id === actor.id) applyUser(result.user)
      invalidate()
      closeDrawer()
    },
    onError: (error, variables) => {
      if (error instanceof ApiError && error.status === 409) {
        push('error', t('users.conflictToast'), t('users.conflictDescription'))
        queryClient.invalidateQueries({ queryKey: ['user', variables.id] })
        invalidate()
      }
    },
  })

  const deleteMutation = useMutation({
    mutationFn: (target: User) => api.deleteUser(target.id, target.version),
    onSuccess: () => {
      push('success', t('users.deletedToast'), t('users.deletedDescription'))
      setDeleteTarget(null)
      if (editing) closeDrawer()
      invalidate()
    },
    onError: (error) => {
      push('error', t('users.deleteFailed'), errorText(error))
    },
  })

  const resetMutation = useMutation({
    mutationFn: ({ id, password }: { id: string; password: string }) =>
      api.resetPassword(id, password),
    onSuccess: () => {
      push('success', t('users.passwordResetToast'), t('users.passwordResetDescription'))
      setResetTarget(null)
      setNewPassword('')
      invalidate()
    },
    onError: (error) => {
      push('error', t('users.passwordResetFailed'), errorText(error))
    },
  })

  const toggleSort = (column: string) => {
    update({ sort: column, order: sort === column && order === 'asc' ? 'desc' : 'asc' })
  }

  const hasSelection = roleFilter !== 'all' || statusFilter !== 'all'
  const filtersActive = hasSelection || search.trim() !== ''
  const clearFilters = () => {
    roleSelect.current?.focus()
    update({ roleFilter: 'all', statusFilter: 'all' })
  }

  const rows = usersQuery.data?.items ?? []
  const total = usersQuery.data?.total ?? 0

  const handleCreate = async (payload: CreateUserPayload) => {
    await createMutation.mutateAsync(payload)
  }

  const handleUpdate = async (id: string, payload: UpdateUserPayload) => {
    await updateMutation.mutateAsync({ id, payload })
  }

  return (
    <>
      <div className="section users-section">
        <div className="toolbar users-toolbar">
          <div className="toolbar-filters">
            <ResourceSearch label={t('users.searchLabel')} placeholder={t('users.searchPlaceholder')}
              value={search} onChange={setSearch} />

            <Select ref={roleSelect} aria-label={t('users.filterByRole')} value={roleFilter} data-filtered={roleFilter !== 'all'}
              onChange={(event) => update({ roleFilter: event.target.value })}>
              <option value="all">{t('users.allRoles')}</option>
              {(rolesQuery.data?.items ?? []).map((role) => <option key={role.key} value={role.key}>
                {roleText(role, 'name', locale)}
              </option>)}
            </Select>

            <Select
              aria-label={t('users.filterByStatus')}
              value={statusFilter} data-filtered={statusFilter !== 'all'}
              onChange={(event) => update({ statusFilter: event.target.value })}
            >
              <option value="all">{t('users.allStatuses')}</option>
              <option value="active">{t('status.active')}</option>
              <option value="invited">{t('status.invited')}</option>
              <option value="suspended">{t('status.suspended')}</option>
            </Select>

            <ClearFilters active={hasSelection} onClear={clearFilters} />
          </div>

          <div className="toolbar-actions">
            <ResourceCreate label={t('users.add')}
              disabled={!can('platform:users:create')}
              onClick={openCreate} />
          </div>
        </div>

        {routeUserId && !editing ? <div className="users-detail-feedback" role={routeUser.isError ? 'alert' : 'status'}>
          {routeUser.isError ? <>
            <span>{errorText(routeUser.error)}</span>
            <Button size="sm" onClick={() => void routeUser.refetch()}>{t('common.retry')}</Button>
            <Button size="sm" variant="ghost" onClick={closeDrawer}>{t('common.back')}</Button>
          </> : <Spinner />}
        </div> : null}
        <div className="table-card users-table">
          {usersQuery.isPending ? (
            <div className="users-table-state"><TableSkeleton rows={6} columns={5} /></div>
          ) : usersQuery.isError ? (
            <div className="users-table-state" role="alert">
              <p className="field-error">{errorText(usersQuery.error)}</p>
              <Button size="sm" onClick={() => void usersQuery.refetch()}>{t('common.retry')}</Button>
            </div>
          ) : rows.length === 0 ? (
            <EmptyState
              title={t(filtersActive ? 'users.emptyFilteredTitle' : 'users.emptyTitle')}
              description={t(filtersActive ? 'users.emptyFilteredDescription' : 'users.emptyDescription')}
            />
          ) : (
            <div className="table-scroll" role="region" aria-label={t('nav.users')} tabIndex={0}>
              <table className="table table-users" data-actions={actions}>
                <colgroup><col /><col /><col /><col /><col /><col />{actions > 0 && <col />}</colgroup>
                <thead>
                  <tr>
                    <SortHeader label={t('users.colUser')} column="name"
                      sort={sort} order={order} onSort={toggleSort} />
                    <SortHeader label={t('users.colUsername')} column="username"
                      sort={sort} order={order} onSort={toggleSort} />
                    <th scope="col">{t('users.colRole')}</th>
                    <th scope="col">{t('users.colStatus')}</th>
                    <SortHeader label={t('users.colLastSignIn')} column="last_login_at"
                      sort={sort} order={order} onSort={toggleSort} />
                    <SortHeader label={t('users.colCreated')} column="created_at"
                      sort={sort} order={order} onSort={toggleSort} />
                    {actions > 0 && <th scope="col" className="users-actions-column" aria-label={t('common.actions')} />}
                  </tr>
                </thead>
                <tbody>
                  {rows.map((row) => {
                    const isSelf = row.id === actor?.id
                    return (
                      <tr
                        key={row.id}
                        className="row-clickable"
                        onClick={() => navigate(userPath(row.id), { state: { accounts } })}
                      >
                        <td>
                          <Link className="cell-user users-user-link" to={userPath(row.id)} state={{ accounts }} onClick={(event) => event.stopPropagation()}>
                            <Avatar name={row.name} size={26} />
                            <span className="cell-name" title={row.name}>{row.name}</span>
                            {isSelf ? <span className="self-chip">{t('users.you')}</span> : null}
                          </Link>
                        </td>
                        <td className="users-account">
                          <span className="cell-handle">@{row.username}</span>
                          {row.email ? <span className="cell-email" title={t('users.colEmail')}>{row.email}</span> : null}
                        </td>
                        <td>
                          <RoleBadge role={row.role} />
                        </td>
                        <td>
                          <StatusBadge status={row.status} />
                        </td>
                        <td className="cell-muted" title={row.lastLoginAt ? dateTime(row.lastLoginAt) : undefined}>
                          <span className="users-date-label">{t('users.colLastSignIn')}</span>{relative(row.lastLoginAt)}
                        </td>
                        <td className="cell-muted">
                          <span className="users-date-label">{t('users.colCreated')}</span>{date(row.createdAt)}
                        </td>
                        {actions > 0 && <td className="users-actions-column" onClick={event => event.stopPropagation()}>
                          <div className="user-actions">
                            {mayInspect && <Link className="icon-btn" {...insightHint}
                              aria-label={`${t('nav.insights')} · @${row.username}`}
                              to={`/insights/person/${encodeURIComponent(row.id)}?tab=${can('analytics:sessions') ? 'sessions' : 'path'}`}
                              state={{ source: 'accounts', accounts }}><PulseIcon size={16} /></Link>}
                            {mayReset && <IconButton type="button" aria-haspopup="dialog"
                              label={`${t('users.resetPassword')} · @${row.username}`} hint={t('users.resetPassword')}
                              onClick={() => {
                                setNewPassword('')
                                setResetTarget(row)
                              }}>
                              <KeyIcon size={16} />
                            </IconButton>}
                            {mayDelete && <DeleteTrigger label={`${t('users.deleteAccount')} · @${row.username}`}
                              disabled={isSelf} onClick={() => setDeleteTarget(row)} />}
                          </div>
                        </td>}
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
          )}
        </div>

        {total > 0 ? (
          <Pagination page={page} pageSize={PAGE_SIZE} total={total} onPageChange={page => update({ page })} />
        ) : null}
      </div>

      {creating || editing ? <UserDrawer
        key={editing?.id ?? 'new'}
        mode={creating ? 'create' : 'edit'}
        user={editing}
        roles={rolesQuery.data?.items ?? []}
        actorRole={actor?.role ?? 'member'}
        actorId={actor?.id ?? ''}
        onClose={closeDrawer}
        onCreate={handleCreate}
        onUpdate={handleUpdate}
        onDelete={setDeleteTarget}
      /> : null}

      <Modal
        open={Boolean(deleteTarget)}
        busy={deleteMutation.isPending}
        onClose={() => setDeleteTarget(null)}
        title={t('users.deleteTitle')}
        description={deleteTarget ? `@${deleteTarget.username}` : undefined}
        footer={
          <>
            <Button variant="ghost" disabled={deleteMutation.isPending} onClick={() => setDeleteTarget(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              variant="danger"
              loading={deleteMutation.isPending}
              onClick={() => deleteTarget && deleteMutation.mutate(deleteTarget)}
            >
              {t('users.deleteAccount')}
            </Button>
          </>
        }
      >
        <p className="modal-copy">
          {t('users.deleteBody', { name: deleteTarget?.name ?? '' })}
        </p>
      </Modal>

      <Modal
        open={Boolean(resetTarget)}
        busy={resetMutation.isPending}
        onClose={() => setResetTarget(null)}
        title={t('users.resetPasswordTitle')}
        description={resetTarget ? `@${resetTarget.username}` : undefined}
        footer={
          <>
            <Button variant="ghost" disabled={resetMutation.isPending} onClick={() => setResetTarget(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              variant="primary"
              loading={resetMutation.isPending}
              disabled={!newPassword || Boolean(passwordIssue)}
              onClick={() =>
                resetTarget && resetMutation.mutate({ id: resetTarget.id, password: newPassword })
              }
            >
              {t('users.resetPassword')}
            </Button>
          </>
        }
      >
        {/* The operator reads this out or sends it on; it never comes back from the
            API, so the box is the only copy. */}
        <Field label={t('drawer.password')} htmlFor="reset-password" help={t('drawer.passwordHint')}
          validation={passwordIssue ? t(passwordIssue) : undefined}>
          <Input
            id="reset-password"
            required
            type="password"
            autoComplete="new-password"
            value={newPassword}
            onChange={(event) => setNewPassword(event.target.value)}
          />
        </Field>
        <p className="field-hint">{t('users.firstPasswordNotice')}</p>
      </Modal>

    </>
  )
}
