import { useEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { keepPreviousData, useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Avatar, Button, Field, Input, Modal, Pagination, Tabs, Toggle } from '@console/components/ui'
import { useContentLanguage } from '@console/state/contentLanguage'
import { LocalizedContent } from '@console/components/LocalizedContent'
import { roleText, roleTranslation } from '../../state/roles'
import { PlusIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { locales, type Locale, type MessageKey } from '@console/i18n/locales'
import { ApiError, adminApi as api } from '@console/lib/api'
import { useToast } from '@console/state/toast'
import { useAuth } from '@console/state/auth'
import type { RoleInfo, RoleTranslation, User } from '@console/types'
import { AdminLoadError, AdminLoading } from '../AdminQueryFeedback'

type Tab = 'members' | 'details' | 'permissions'

/** How many accounts the member tab holds before it pages: a role is a short list, but not a capped one. */
const MEMBER_PAGE = 20

export function RoleDialog({
  open,
  role,
  onClose,
}: {
  open: boolean
  role: RoleInfo | null
  onClose: () => void
}) {
  const { t, locale, permLabel, permDescription, errorText, fieldText } =
    useI18n()
  const contentLocale = useContentLanguage()
  const { push } = useToast()
  const { can } = useAuth()
  const queryClient = useQueryClient()

  const [tab, setTab] = useState<Tab>('members')
  const [key, setKey] = useState('')
  const [translations, setTranslations] = useState<Record<string, RoleTranslation>>({})
  const [isDefault, setIsDefault] = useState(false)
  const [editedPermissions, setEditedPermissions] = useState<Set<string>>()
  const [memberSearch, setMemberSearch] = useState('')
  const [debouncedMemberSearch, setDebouncedMemberSearch] = useState('')
  const [memberPage, setMemberPage] = useState(1)
  const [comboOpen, setComboOpen] = useState(false)
  const [comboAnchor, setComboAnchor] = useState<DOMRect | null>(null)
  const comboRef = useRef<HTMLDivElement>(null)
  const [fields, setFields] = useState<Record<string, string>>({})
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)

  const permissionsQuery = useQuery({
    queryKey: ['permissions'],
    queryFn: api.permissions,
    enabled: open && Boolean(role),
    staleTime: 300_000,
  })

  const rolePermissionsQuery = useQuery({
    queryKey: ['role-permissions', role?.key],
    queryFn: () => api.rolePermissions(role!.key),
    enabled: open && Boolean(role),
  })

  const candidates = useInfiniteQuery({
    queryKey: ['users', 'role-member-candidates', debouncedMemberSearch],
    queryFn: ({ pageParam }) => api.listUsers({ q: debouncedMemberSearch, page: pageParam, pageSize: 8 }),
    enabled: open && tab === 'members' && debouncedMemberSearch.length > 0,
    initialPageParam: 1,
    getNextPageParam: (last) => last.page * last.pageSize < last.total ? last.page + 1 : undefined,
  })

  const membersQuery = useQuery({
    queryKey: ['role-members', role?.key, memberPage],
    queryFn: () => api.roleMembers(role!.key, { page: memberPage, pageSize: MEMBER_PAGE }),
    enabled: open && Boolean(role) && tab === 'members',
    placeholderData: keepPreviousData,
  })

  useEffect(() => {
    if (!open) return
    setTab(role ? 'members' : 'details')
    setKey(role?.key ?? '')
    setTranslations(role?.translations ?? {})
    setIsDefault(role?.isDefault ?? false)
    setEditedPermissions(undefined)
    setMemberSearch('')
    setDebouncedMemberSearch('')
    setMemberPage(1)
    setFields({})
    setError('')
    setSaving(false)
  }, [open, role])

  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedMemberSearch(memberSearch.trim()), 240)
    return () => window.clearTimeout(timer)
  }, [memberSearch])

  // The bubble is portalled out of the dialog: .modal clips its overflow, so an
  // absolutely positioned list would be cut at the dialog edge. It re-measures on
  // scroll and resize for the same reason a dropdown inside a scroll box does.
  useEffect(() => {
    if (!comboOpen) {
      setComboAnchor(null)
      return
    }
    const measure = () => {
      const rect = comboRef.current?.getBoundingClientRect()
      if (rect) setComboAnchor(rect)
    }
    measure()
    window.addEventListener('scroll', measure, true)
    window.addEventListener('resize', measure)
    return () => {
      window.removeEventListener('scroll', measure, true)
      window.removeEventListener('resize', measure)
    }
  }, [comboOpen])

  const canAssign = can('platform:users:update')
  const memberIds = new Set((membersQuery.data?.items ?? []).map((member) => member.id))
  const matched = candidates.data?.pages.flatMap((page) => page.items) ?? []
  const suggestions = matched.filter(
    (candidate) => candidate.role !== role?.key && !memberIds.has(candidate.id),
  )

  // Membership is a property of the account, so "adding" here is the same write
  // as changing a role in the user drawer — issued from the side the operator is
  // already looking at.
  const assignMutation = useMutation({
    mutationFn: (candidate: User) =>
      api.updateUser(candidate.id, { role: role!.key, expectedVersion: candidate.version }),
    onSuccess: (_result, candidate) => {
      push('success', t('access.memberAssigned'), candidate.name)
      setMemberSearch('')
      queryClient.invalidateQueries({ queryKey: ['role-members', role?.key] })
      queryClient.invalidateQueries({ queryKey: ['users'] })
      queryClient.invalidateQueries({ queryKey: ['overview'] })
    },
    onError: (err) => {
      push('error', t('access.roleSaveFailed'), errorText(err))
    },
  })

  const lockedIdentity = Boolean(role?.builtin)
  const lockedPermissions = role?.key === 'owner'
  const patchTranslation = (language: Locale, patch: Partial<RoleTranslation>) => setTranslations((current) =>
    ({ ...current, [language]: { ...(current[language] ?? { name: '', description: '' }), ...patch } }))
  const changes = Object.fromEntries(locales.flatMap((language) => {
    const draft = translations[language]
    if (!draft) return []
    const name = draft.name.trim()
    const description = draft.description.trim()
    const original = role?.translations?.[language]
    return name === (original?.name ?? '') && description === (original?.description ?? '') ? [] : [[language, { name, description }]]
  }))
  const hasName = contentLocale ? Boolean(translations[contentLocale]?.name.trim()) :
    Object.values(translations).some(({ name }) => name.trim())
  const detailsDirty = Object.keys(changes).length > 0 || isDefault !== role?.isDefault
  const originalPermissions = useMemo(
    () => new Set(rolePermissionsQuery.data?.items ?? []),
    [rolePermissionsQuery.data],
  )
  const granted = editedPermissions ?? originalPermissions
  const permissionsDirty =
    granted.size !== originalPermissions.size ||
    [...granted].some((item) => !originalPermissions.has(item))
  const permissionsReady = permissionsQuery.isSuccess && rolePermissionsQuery.isSuccess
  const permissionFailure = permissionsQuery.isError ? permissionsQuery : rolePermissionsQuery.isError ? rolePermissionsQuery : undefined

  const permissionGroups = useMemo(() => {
    const items = permissionsQuery.data?.items ?? []
    const byCategory = new Map<string, typeof items>()
    for (const item of items) {
      const bucket = byCategory.get(item.category) ?? []
      bucket.push(item)
      byCategory.set(item.category, bucket)
    }
    return [...byCategory.entries()].map(([category, groupItems]) => ({
      category,
      items: groupItems,
    }))
  }, [permissionsQuery.data])

  const refresh = () => {
    queryClient.invalidateQueries({ queryKey: ['roles'] })
    queryClient.invalidateQueries({ queryKey: ['role-permissions'] })
    queryClient.invalidateQueries({ queryKey: ['overview'] })
  }

  const roleKeyIssue = !role && key.trim() && !/^[a-z][a-z0-9_-]{2,31}$/.test(key.trim().toLowerCase())
    ? t('validation.roleKey') : undefined
  const saveDetails = async () => {
    if (!role && (!key.trim() || roleKeyIssue) || !hasName && !lockedIdentity) return
    setSaving(true)
    setError('')
    setFields({})
    try {
      const result = role ? await api.updateRole(role.key, {
        ...(Object.keys(changes).length ? { translations: changes } : {}),
        ...(isDefault !== role.isDefault ? { isDefault } : {}),
        expectedVersion: role.version,
      }) : await api.createRole({ key: key.trim().toLowerCase(), translations: changes })
      push('success', t(role ? 'access.roleUpdated' : 'access.roleCreated'), roleText(result.role, 'name', locale))
      refresh()
      onClose()
    } catch (err) {
      if (err instanceof ApiError) {
        setError(errorText(err))
        setFields(fieldText(err))
      } else {
        setError(t('access.roleSaveFailed'))
      }
    } finally {
      setSaving(false)
    }
  }

  const savePermissions = async () => {
    if (!role || !permissionsReady) return
    setSaving(true)
    setError('')
    try {
      await api.setRolePermissions(role.key, {
        permissions: [...granted],
        expectedVersion: role.version,
      })
      push('success', t('access.permissionsSaved'), role.name)
      refresh()
      onClose()
    } catch (err) {
      if (err instanceof ApiError) {
        setError(errorText(err))
        setFields(fieldText(err))
      } else {
        setError(t('access.roleSaveFailed'))
      }
    } finally {
      setSaving(false)
    }
  }

  const canSave =
    tab === 'details'
      ? (role ? detailsDirty : Boolean(key.trim())) && (hasName || lockedIdentity)
      : permissionsReady && permissionsDirty && !lockedPermissions

  return (
    <Modal
      open={open}
      onClose={onClose}
      size="lg"
      title={role ? t('access.editRole') : t('access.createRole')}
      description={role ? role.description || role.key : undefined}
      footer={
        <>
          <Button variant="ghost" onClick={onClose} disabled={saving}>
            {t('common.cancel')}
          </Button>
          {tab === 'members' ? null : (
            <Button
              variant="primary"
              loading={saving}
              disabled={!canSave}
              onClick={tab === 'permissions' ? savePermissions : saveDetails}
            >
              {role ? t('common.saveChanges') : t('access.createRole')}
            </Button>
          )}
        </>
      }
    >
      <div className="dialog-stack">
        {role ? (
          <Tabs
            value={tab}
            onChange={(value) => setTab(value)}
            label={t('access.editRole')}
            items={[
              { value: 'members', label: t('access.tabMembers') },
              { value: 'details', label: t('access.tabDetails') },
              { value: 'permissions', label: t('access.tabPermissions') },
            ]}
          />
        ) : null}

        {tab === 'members' && role ? (
          <>
            {/* Membership here is a property of the account, so adding someone
                means changing their role — the same write the user drawer does,
                from the side an operator is already looking at. */}
            {canAssign ? (
              <div className="search-box" ref={comboRef}>
                <input
                  className="search-input"
                  placeholder={t('access.addMember')}
                  value={memberSearch}
                  onChange={(event) => {
                    setMemberSearch(event.target.value)
                    setComboOpen(true)
                  }}
                  onFocus={() => setComboOpen(true)}
                  onBlur={() => window.setTimeout(() => setComboOpen(false), 150)}
                  onKeyDown={(event) => {
                    if (event.key === 'Escape') setComboOpen(false)
                  }}
                  aria-label={t('access.addMember')}
                />
              </div>
            ) : null}

            {membersQuery.isPending ? <AdminLoading /> : membersQuery.isError ? (
              <AdminLoadError error={membersQuery.error} retrying={membersQuery.isFetching}
                retry={() => void membersQuery.refetch()} />
            ) : (membersQuery.data?.items ?? []).length === 0 ? (
              <p className="field-hint">
                {canAssign ? t('access.addMemberHint') : t('access.noMembers')}
              </p>
            ) : (
              <>
                <div className="member-list-box">
                  {(membersQuery.data?.items ?? []).map((member) => (
                    <div className="member-list-row" key={member.id}>
                      <div className="member-list-identity">
                        <Avatar name={member.name} size={22} />
                        <div className="member-list-text">
                          <span className="member-list-name">{member.name}</span>
                          <span className="member-list-meta">
                            {member.email || `@${member.username}`}
                          </span>
                        </div>
                      </div>
                    </div>
                  ))}
                </div>
                {(membersQuery.data?.total ?? 0) > MEMBER_PAGE ? (
                  <Pagination
                    page={memberPage}
                    pageSize={MEMBER_PAGE}
                    total={membersQuery.data?.total ?? 0}
                    onPageChange={setMemberPage}
                  />
                ) : null}
              </>
            )}

            {comboOpen && comboAnchor && debouncedMemberSearch && memberSearch.trim() === debouncedMemberSearch
              ? createPortal(
                  <div
                    className="combo-popover"
                    style={{
                      top: comboAnchor.bottom + 4,
                      left: comboAnchor.left,
                      width: comboAnchor.width,
                    }}
                    role="listbox"
                  >
                    {candidates.isPending ? (
                      <p className="combo-empty">{t('access.searching')}</p>
                    ) : suggestions.length === 0 && !candidates.hasNextPage ? (
                      <p className="combo-empty">
                        {matched.length > 0
                          ? t('access.allMembers')
                          : t('groups.noCandidates', { query: memberSearch.trim() })}
                      </p>
                    ) : (
                      suggestions.map((candidate) => (
                        <button
                          key={candidate.id}
                          type="button"
                          role="option"
                          aria-selected={false}
                          className="access-pick"
                          disabled={assignMutation.isPending}
                          // Keep focus in the input so the bubble does not close
                          // before the click lands.
                          onMouseDown={(event) => event.preventDefault()}
                          onClick={() => {
                            setComboOpen(false)
                            assignMutation.mutate(candidate)
                          }}
                        >
                          <Avatar name={candidate.name} size={22} />
                          <span className="access-pick-name">{candidate.name}</span>
                          <span className="cell-handle">@{candidate.username}</span>
                          <PlusIcon size={13} />
                        </button>
                      ))
                    )}
                    {candidates.hasNextPage ? <Button type="button" size="sm"
                      loading={candidates.isFetchingNextPage} onMouseDown={(event) => event.preventDefault()}
                      onClick={() => void candidates.fetchNextPage({ cancelRefetch: false })}>{t('common.loadMore')}</Button> : null}
                  </div>,
                  document.body,
                )
              : null}

          </>
        ) : null}

        {tab === 'details' ? (
          <>
            {!role ? (
              <Field
                label={t('access.roleKey')}
                htmlFor="role-key"
                help={t('access.roleKeyHint')}
                error={fields.key} validation={roleKeyIssue}
              >
                <Input
                  id="role-key" required
                  value={key}
                  invalid={Boolean(fields.key)}
                  onChange={(event) => setKey(event.target.value)}
                  autoComplete="off"
                  autoCapitalize="none"
                  spellCheck={false}
                />
              </Field>
            ) : null}

            <LocalizedContent primary={contentLocale ?? locale} defaultLocale={contentLocale} readOnly={lockedIdentity}
              written={(language) => Boolean(translations[language]?.name.trim() || translations[language]?.description.trim())}
              errorLocale={locales.find((language) => Object.keys(fields).some((field) =>
                field.startsWith(`translations.${language}.`)))}
              hint={lockedIdentity ? undefined : t(contentLocale ? 'contentLanguage.roleRequired' : 'contentLanguage.roleHint')}>
              {(language) => {
                const entry = translations[language]
                const nameId = `role-name-${language}`
                const descriptionId = `role-desc-${language}`
                return <>
                  <Field label={t('access.roleName')} htmlFor={nameId}
                    error={fields[`translations.${language}.name`] || (language === locale ? fields.name : undefined)}>
                    <Input id={nameId} required={!lockedIdentity && language === contentLocale} lang={language} value={entry?.name ?? ''}
                      placeholder={roleTranslation(translations, 'name', language, contentLocale)}
                      disabled={lockedIdentity} onChange={(event) => patchTranslation(language, { name: event.target.value })} autoComplete="off" />
                  </Field>
                  <Field label={t('access.roleDesc')} htmlFor={descriptionId}
                    error={fields[`translations.${language}.description`] || (language === locale ? fields.description : undefined)}>
                    <Input id={descriptionId} lang={language} value={entry?.description ?? ''}
                      placeholder={roleTranslation(translations, 'description', language, contentLocale)}
                      disabled={lockedIdentity} onChange={(event) => patchTranslation(language, { description: event.target.value })} autoComplete="off" />
                  </Field>
                </>
              }}
            </LocalizedContent>

            {role && lockedIdentity ? (
              <p className="field-hint">{t('access.builtinLocked')}</p>
            ) : null}

            {role ? (
              <div className="detail-row" title={t('access.defaultHint')}>
                <span>{t('access.defaultRole')}</span>
                <Toggle
                  checked={isDefault}
                  onChange={setIsDefault}
                  label={t('access.defaultRole')}
                />
              </div>
            ) : (
              <p className="field-hint">{t('access.rankAuto')}</p>
            )}
          </>
        ) : null}

        {tab === 'permissions' && role ? (
          <>
            <p className="field-hint">
              {lockedPermissions ? t('access.ownerPermissionsLocked') : t('access.permissionsHint')}
            </p>
            {permissionFailure ? <AdminLoadError error={permissionFailure.error} retrying={permissionFailure.isFetching}
              retry={() => void permissionFailure.refetch()} /> : !permissionsReady ? <AdminLoading /> : permissionGroups.map((group) => (
              <div className="permission-group" key={group.category}>
                <p className="permission-group-title">
                  {t(`perm.category.${group.category}` as MessageKey)}
                </p>
                <div className="permission-list">
                  {group.items.map((permission) => {
                    const checked = granted.has(permission.key)
                    return (
                      <label className="permission-row" key={permission.key}>
                        <input
                          type="checkbox"
                          checked={checked}
                          disabled={saving || lockedPermissions}
                          onChange={() =>
                            setEditedPermissions((current) => {
                              const next = new Set(current ?? originalPermissions)
                              if (next.has(permission.key)) next.delete(permission.key)
                              else next.add(permission.key)
                              return next
                            })
                          }
                        />
                        <span className="permission-text">
                          <span className="permission-name">
                            {permLabel(permission.key, permission.name)}
                          </span>
                          <span className="permission-desc">
                            {permDescription(permission.key, permission.description)}
                          </span>
                        </span>
                      </label>
                    )
                  })}
                </div>
              </div>
            ))}
          </>
        ) : null}

        {error ? (
          <p className="field-error" role="alert">
            {error}
          </p>
        ) : null}
        {fields.permissions ? <p className="field-error">{fields.permissions}</p> : null}
      </div>
    </Modal>
  )
}
