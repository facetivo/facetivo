import { createContext, useContext, useEffect, useMemo } from 'react'
import type { ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Navigate, useLocation, useNavigate, useParams } from 'react-router-dom'
import { api } from '@console/lib/api'
import type { Group } from '@console/types'
import { useI18n } from '@console/i18n'
import { Button } from '@console/components/ui'
import { UsersIcon } from '@console/components/icons'

// A space is the top of the workbench: a person's own, or one group's. Everything else — the pages,
// the datasets, an agent — is filed inside one, and the address says which.
export const PERSONAL_SPACE = 'me'

const REMEMBERED = 'facetivo.space'

export function rememberedSpace(): string {
  try {
    const value = localStorage.getItem(REMEMBERED)
    if (value) return value
  } catch {
    // Private mode: the address still works, there is just nothing to remember.
  }
  return PERSONAL_SPACE
}

export interface Space {
  /** `me`, or the id of a group. It is what the address carries. */
  key: string
  personal: boolean
  /** The group this space is, or null for the person's own. */
  group: Group | null
  groups: Group[]
  /** An address naming a group this account is not in. */
  missing: boolean
  /** The space as a request names it: empty for the person's own, a group id otherwise. */
  homeKey: string
  /** An address for a page inside this space. */
  href: (path?: string) => string
  /** Whether a switch is a switch: the same space is not a place to go. */
  is: (key: string) => boolean
}

const SpaceContext = createContext<Space | null>(null)

/**
 * The space something filed under a group belongs to: the group's own, or the person's when it was
 * filed under none. `me` is a key the address understands, not a missing value.
 */
export const spaceKeyOf = (groupId?: string | null) => groupId || PERSONAL_SPACE

/**
 * An address inside a space named by its key.
 *
 * For a link that is about somewhere else: a thread with an agent lives in the agent's space, not in
 * the one the link happened to be opened from, and building it from `useSpace()` would land on a page
 * whose list does not hold it.
 */
export function spaceHref(key: string, path = ''): string {
  return `/s/${spaceKeyOf(key)}${path === '' || path === '/' ? '' : path}`
}

export function useSpace(): Space {
  const value = useContext(SpaceContext)
  if (!value) throw new Error('useSpace must be used inside a space')
  return value
}

// A page that can be opened outside every space — a shared link, in practice — cannot assume there
// is one. It is still a question worth asking out loud, so this answers null rather than throwing.
export function useSpaceOrNull(): Space | null {
  return useContext(SpaceContext)
}

export function SpaceProvider({ children }: { children: ReactNode }) {
  const { space = PERSONAL_SPACE } = useParams<{ space?: string }>()
  const key = space || PERSONAL_SPACE

  // The groups this account is in are the spaces it may enter. The server answers who is in what;
  // the page does not keep a second copy of that answer.
  const groupsQuery = useQuery({
    queryKey: ['groups', 'mine', 'spaces'],
    queryFn: () => api.listGroups({ mine: '1', pageSize: 100 }),
    staleTime: 60_000,
  })
  const groups = groupsQuery.data?.items ?? []
  const group = key === PERSONAL_SPACE ? null : (groups.find((one) => one.id === key) ?? null)
  const missing = key !== PERSONAL_SPACE && groupsQuery.isSuccess && group === null

  useEffect(() => {
    if (key === PERSONAL_SPACE || group) {
      try {
        localStorage.setItem(REMEMBERED, key)
      } catch {
        // Private mode: the choice lasts this session, which is still one session.
      }
    }
  }, [key, group])

  const value = useMemo<Space>(
    () => ({
      key,
      personal: key === PERSONAL_SPACE,
      group,
      groups,
      missing,
      homeKey: key === PERSONAL_SPACE ? '' : key,
      href: (path = '') => spaceHref(key, path),
      is: (other) => other === key,
    }),
    [key, group, groups, missing],
  )

  if (!groupsQuery.isSuccess) return <div className="boot" />
  if (missing) return <SpaceUnavailable spaceKey={key} />
  return <SpaceContext.Provider value={value}>{children}</SpaceContext.Provider>
}

// An address that names a group this account is not in. It is said rather than redirected: a page
// that quietly lands somewhere else teaches the reader that the address meant nothing.
function SpaceUnavailable({ spaceKey }: { spaceKey: string }) {
  const { t } = useI18n()
  const navigate = useNavigate()
  return (
    <div className="wb-space-gone">
      <span className="ag-empty-glyph">
        <UsersIcon size={26} />
      </span>
      <h1 className="ag-empty-title">{t('spaces.unavailableTitle')}</h1>
      <p className="ag-empty-text">{t('spaces.unavailableText')}</p>
      <p className="wb-space-gone-id">{spaceKey}</p>
      <Button variant="primary" onClick={() => navigate(`/s/${PERSONAL_SPACE}`, { replace: true })}>
        {t('spaces.backToPersonal')}
      </Button>
    </div>
  )
}

// An address from before spaces: the section and the id are kept, the space is the last one used.
export function LegacyRedirect() {
  const location = useLocation()
  const suffix = location.pathname === '/' ? '' : location.pathname
  return (
    <Navigate
      to={`/s/${rememberedSpace()}${suffix}${location.search}${location.hash}`}
      replace
    />
  )
}

// A section that does not exist, inside a space that does: the space's front page, which is where
// a mistyped address belongs — not a page named after the typo.
export function SpaceHome() {
  const space = useSpace()
  return <Navigate to={space.href()} replace />
}
