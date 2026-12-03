import { createContext, useContext, useEffect, useMemo } from 'react'
import type { ReactNode } from 'react'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Navigate, useLocation, useNavigate, useParams } from 'react-router-dom'
import { workbenchApi as api, ApiError } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import type { Group } from '@console/types'
import { useI18n } from '@console/i18n'
import { Button, Spinner } from '@console/components/ui'
import { nextPage, useLoaded } from '../paging'
import { shortenWorkspaceURL, workspaceRouteID } from '../routing/workspaceUrl'

export const PERSONAL_SPACE = 'me'
const rememberedKey = (userId?: string) => `facetivo.space${userId ? `:${userId}` : ''}`

export function rememberedSpace(userId?: string): string {
  try {
    return localStorage.getItem(rememberedKey(userId)) || PERSONAL_SPACE
  } catch {
    return PERSONAL_SPACE
  }
}

export function useSpaces() {
  const { user } = useAuth()
  const query = useInfiniteQuery({
    queryKey: ['groups', 'mine', 'spaces', user?.id],
    queryFn: ({ pageParam }) => api.listGroups({ mine: '1', pageSize: 100, page: pageParam }),
    initialPageParam: 1,
    getNextPageParam: nextPage,
    enabled: Boolean(user),
    staleTime: 60_000,
  })
  return { query, groups: useLoaded(query.data) }
}

export interface Space {
  key: string
  personal: boolean
  group: Group | null
  groups: Group[]
  missing: boolean
  homeKey: string
  canEdit: boolean
  canManage: boolean
  groupsLoading: boolean
  groupsError: unknown
  hasMoreGroups: boolean
  loadMoreGroups: () => void
  retryGroups: () => void
  href: (path?: string) => string
  is: (key: string) => boolean
}

const SpaceContext = createContext<Space | null>(null)
export const spaceKeyOf = (groupId?: string | null) => groupId || PERSONAL_SPACE

export function spaceHref(key: string, path = ''): string {
  return shortenWorkspaceURL(`/s/${encodeURIComponent(spaceKeyOf(key))}${path === '' || path === '/' ? '' : path}`)
}

export function useSpace(): Space {
  const value = useContext(SpaceContext)
  if (!value) throw new Error('useSpace must be used inside a space')
  return value
}

export function useSpaceOrNull(): Space | null {
  return useContext(SpaceContext)
}

export function SpaceProvider({ children }: { children: ReactNode }) {
  const { space = PERSONAL_SPACE } = useParams<{ space?: string }>()
  const { user } = useAuth()
  const { t, errorText } = useI18n()
  const location = useLocation()
  const navigate = useNavigate()
  const key = workspaceRouteID(space || PERSONAL_SPACE)
  const { query, groups } = useSpaces()
  const access = useQuery({
    queryKey: ['groups', 'access', key, user?.id],
    queryFn: () => api.groupAccess(key),
    enabled: key !== PERSONAL_SPACE,
    staleTime: 30_000,
  })
  const group = key === PERSONAL_SPACE ? null : access.data?.group ?? null
  const unavailable = key !== PERSONAL_SPACE && (access.data?.canEnter === false ||
    access.error instanceof ApiError && [403, 404].includes(access.error.status))

  useEffect(() => {
    if (key === PERSONAL_SPACE || access.data?.canEnter) {
      try { localStorage.setItem(rememberedKey(user?.id), key) } catch { /* URL remains authoritative. */ }
    }
  }, [key, user?.id, access.data?.canEnter])

  const value = useMemo<Space>(() => ({
    key, personal: key === PERSONAL_SPACE, group, groups, missing: unavailable,
    homeKey: key === PERSONAL_SPACE ? '' : key,
    canEdit: key === PERSONAL_SPACE || Boolean(access.data?.canEdit),
    canManage: Boolean(access.data?.canManage),
    groupsLoading: query.isFetching,
    groupsError: query.error,
    hasMoreGroups: Boolean(query.hasNextPage),
    loadMoreGroups: () => { if (!query.isFetching) void query.fetchNextPage() },
    retryGroups: () => { void query.refetch() },
    href: (path = '') => spaceHref(key, path),
    is: (other) => other === key,
  }), [key, group, groups, unavailable, access.data, query])

  if (key !== PERSONAL_SPACE && !access.data) {
    return <div className="wb-space-gone" role={access.isError ? 'alert' : 'status'}>
      {access.isPending ? <Spinner /> : <p>{t(unavailable ? 'spaces.unavailableText' : 'common.loadFailed')}</p>}
      {access.isError && !unavailable ? <>
        <p>{errorText(access.error)}</p>
        <Button onClick={() => void access.refetch()}>{t('common.retry')}</Button>
      </> : null}
      <Button onClick={() => navigate(spaceHref(PERSONAL_SPACE), { replace: true })}>{t('spaces.backToPersonal')}</Button>
    </div>
  }
  if (unavailable) return <div className="wb-space-gone" role="alert">
    <h1 className="ag-empty-title">{t('spaces.unavailableTitle')}</h1>
    <p>{t('spaces.unavailableText')}</p>
    <Button onClick={() => navigate(spaceHref(PERSONAL_SPACE), { replace: true })}>{t('spaces.backToPersonal')}</Button>
  </div>
  const canonicalPath = shortenWorkspaceURL(location.pathname)
  if (canonicalPath !== location.pathname) {
    return <Navigate to={{ pathname: canonicalPath, search: location.search, hash: location.hash }}
      state={location.state} replace />
  }
  return <SpaceContext.Provider value={value}>{children}</SpaceContext.Provider>
}

export function LegacyRedirect() {
  const location = useLocation()
  const { user } = useAuth()
  const suffix = location.pathname === '/' ? '' : location.pathname
  return <Navigate to={spaceHref(rememberedSpace(user?.id), suffix + location.search + location.hash)}
    state={location.state} replace />
}

export function SpaceHome() {
  const space = useSpace()
  return <Navigate to={space.href()} replace />
}
