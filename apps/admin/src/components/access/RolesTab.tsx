import { useMemo, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Button, EmptyState, IconButton, Modal, Spinner } from '@console/components/ui'
import { PlusIcon, SearchIcon, TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { adminApi as api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { useRoles } from '../../state/roles'
import { useToast } from '@console/state/toast'
import type { RoleInfo } from '@console/types'
import { RoleDialog } from './RoleDialog'
import '../resource-list.css'

export function RolesTab() {
  const { t, errorText } = useI18n()
  const { roles, isPending, error, retry, name, description } = useRoles()
  const { can } = useAuth()
  const { push } = useToast()
  const queryClient = useQueryClient()

  const [search, setSearch] = useState('')
  const [creating, setCreating] = useState(false)
  const [editTarget, setEditTarget] = useState<RoleInfo | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<RoleInfo | null>(null)

  const canManage = can('platform:roles:update')

  const deleteMutation = useMutation({
    mutationFn: (target: RoleInfo) => api.deleteRole(target.key, target.version),
    onSuccess: (_data, target) => {
      push('success', t('access.roleDeleted'), target.name)
      setDeleteTarget(null)
      queryClient.invalidateQueries({ queryKey: ['roles'] })
      queryClient.invalidateQueries({ queryKey: ['overview'] })
    },
    onError: (error) => {
      push('error', t('access.roleSaveFailed'), errorText(error))
    },
  })

  const filtered = useMemo(() => {
    const all = roles
    const query = search.trim().toLowerCase()
    if (!query) return all
    return all.filter(
      (role) =>
        role.key.includes(query) ||
        name(role.key).toLowerCase().includes(query) || role.name.toLowerCase().includes(query) ||
        description(role.key).toLowerCase().includes(query) || role.description.toLowerCase().includes(query),
    )
  }, [description, name, roles, search])

  return (
    <div className="access-tab">
      <div className="access-toolbar">
        <div className="search-box">
          <SearchIcon size={15} className="search-icon" />
          <input
            className="search-input"
            placeholder={t('access.searchRoles')}
            value={search}
            onChange={(event) => setSearch(event.target.value)}
            aria-label={t('access.searchRoles')}
          />
        </div>
        <Button
          variant="secondary"
          icon={<PlusIcon size={13} />}
          disabled={!canManage}
          title={canManage ? undefined : t('access.ownersOnly')}
          onClick={() => setCreating(true)}
        >
          {t('access.createRole')}
        </Button>
      </div>

      {isPending ? (
        <div className="panel-loading">
          <Spinner />
        </div>
      ) : error ? (
        <p className="field-error" role="alert">
          {errorText(error)} <Button size="sm" onClick={retry}>{t('common.retry')}</Button>
        </p>
      ) : filtered.length === 0 ? (
        <EmptyState
          title={search ? t('access.noResults') : t('access.rolesEmpty')}
          description={search ? '' : t('access.roleRankHint')}
        />
      ) : (
        <div className="access-list admin-resource-list">
          {filtered.map((role) => (
            <div
              className="access-row access-row-clickable admin-resource-row"
              key={role.key}
            >
              <button
                type="button"
                className="access-row-main"
                disabled={!canManage}
                onClick={(event) => {
                  event.stopPropagation()
                  setEditTarget(role)
                }}
              >
                <span className="admin-resource-identity">
                  <span className="access-row-name admin-resource-name" title={name(role.key)}>{name(role.key)}</span>
                </span>
                <span className="admin-resource-states">
                  {role.isDefault ? (
                    <span className="access-chip access-chip-accent">
                      {t('access.defaultBadge')}
                    </span>
                  ) : null}
                  {role.builtin ? <span className="access-chip">{t('access.systemRole')}</span> : null}
                </span>
                <span className="access-row-meta admin-resource-description" title={description(role.key) || role.key}>
                  {description(role.key) || role.key}
                </span>
              </button>
              {canManage && !role.builtin ? (
                <IconButton
                  label={`${t('common.delete')} ${name(role.key)}`}
                  onClick={(event) => {
                    event.stopPropagation()
                    setDeleteTarget(role)
                  }}
                >
                  <TrashIcon size={14} />
                </IconButton>
              ) : null}
            </div>
          ))}
        </div>
      )}

      <RoleDialog open={creating} role={null} onClose={() => setCreating(false)} />
      <RoleDialog open={Boolean(editTarget)} role={editTarget} onClose={() => setEditTarget(null)} />

      <Modal
        open={Boolean(deleteTarget)}
        onClose={() => setDeleteTarget(null)}
        title={t('access.deleteRoleTitle')}
        description={deleteTarget?.name}
        footer={
          <>
            <Button variant="ghost" onClick={() => setDeleteTarget(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              variant="danger"
              loading={deleteMutation.isPending}
              onClick={() => deleteTarget && deleteMutation.mutate(deleteTarget)}
            >
              {t('common.delete')}
            </Button>
          </>
        }
      >
        <p className="modal-copy">{t('access.deleteRoleBody')}</p>
      </Modal>
    </div>
  )
}
