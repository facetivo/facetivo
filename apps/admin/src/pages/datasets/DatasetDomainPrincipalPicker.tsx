import { useEffect, useId, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { useInfiniteQuery } from '@tanstack/react-query'
import { Button, IconButton, Input, Spinner } from '@console/components/ui'
import { CheckIcon, ChevronUpIcon, CloseIcon, PlusIcon, SearchIcon, UserIcon, UserPlusIcon, UsersIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { adminApi as api } from '@console/lib/api'
import type { DatasourceGrant, Paginated } from '@console/types'
import './dataset-domain-access.css'

type PrincipalType = DatasourceGrant['principalType']
type Option = { grant: DatasourceGrant; name: string; username?: string }

export function principalKey(grant: Pick<DatasourceGrant, 'principalId' | 'principalType'>) {
  return grant.principalType + ':' + grant.principalId
}

function nextPage(page: Pick<Paginated<unknown>, 'page' | 'pageSize' | 'total'>) {
  return page.page * page.pageSize < page.total ? page.page + 1 : undefined
}

export function DatasetDomainPrincipalPicker({ chosen, disabled, onSelect, children }: {
  children: ReactNode
  chosen: ReadonlySet<string>
  disabled: boolean
  onSelect: (grant: DatasourceGrant) => void
}) {
  const { t, errorText } = useI18n()
  const panelId = useId()
  const trigger = useRef<HTMLButtonElement>(null)
  const input = useRef<HTMLInputElement>(null)
  const results = useRef<HTMLDivElement>(null)
  const [open, setOpen] = useState(false)
  const [kind, setKind] = useState<PrincipalType>('user')
  const [searchByKind, setSearchByKind] = useState({ user: '', group: '' })
  const search = searchByKind[kind]
  const setSearch = (value: string) => setSearchByKind((previous) => ({ ...previous, [kind]: value }))
  const [debouncedSearch, setDebouncedSearch] = useState('')
  const query = search.trim() ? debouncedSearch : ''
  const waiting = query !== search.trim()

  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedSearch(search.trim()), 220)
    return () => window.clearTimeout(timer)
  }, [search])
  useEffect(() => {
    if (open) input.current?.focus()
  }, [open])
  useEffect(() => {
    if (results.current) results.current.scrollTop = 0
  }, [kind, query])

  const listing = useInfiniteQuery({
    queryKey: ['dataset-domain-principals', kind, query],
    enabled: open && !waiting,
    initialPageParam: 1,
    getNextPageParam: nextPage,
    queryFn: async ({ pageParam }): Promise<Paginated<Option>> => {
      const params = { q: query, page: pageParam, pageSize: 20 }
      if (kind === 'group') {
        const page = await api.listGroups(params)
        return { ...page, items: page.items.map(({ id, name }) => ({
          grant: { principalType: 'group', principalId: id, name }, name,
        })) }
      }
      const page = await api.listUsers(params)
      return { ...page, items: page.items.map(({ id, name, username }) => ({
        grant: { principalType: 'user', principalId: id, name: name || username },
        name: name || username, username: name && name !== username ? username : undefined,
      })) }
    },
  })

  const options = waiting ? [] : listing.data?.pages.flatMap((page) => page.items) ?? []
  const loading = waiting || listing.isPending
  const searchLabel = t(kind === 'user' ? 'users.searchLabel' : 'groups.searchLabel')
  const PrincipalIcon = kind === 'user' ? UserIcon : UsersIcon
  const close = () => {
    setOpen(false)
    trigger.current?.focus()
  }
  const resultButtons = () => Array.from(results.current?.querySelectorAll<HTMLButtonElement>('.domain-principal-option') ?? [])
  const isSelectable = (button: HTMLButtonElement) => !button.disabled && button.getAttribute('aria-disabled') !== 'true'
  const onOptionKey = (event: KeyboardEvent<HTMLButtonElement>) => {
    if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return
    event.preventDefault()
    const buttons = resultButtons()
    const index = buttons.indexOf(event.currentTarget)
    if (event.key === 'ArrowDown') {
      buttons.slice(index + 1).find(isSelectable)?.focus()
    } else {
      ;(buttons.slice(0, index).reverse().find(isSelectable) ?? input.current)?.focus()
    }
  }

  return <div className="domain-principal-picker" role="group" aria-label={t('datasets.domainAccessAdd')}
    onKeyDown={(event) => {
      if (!open || event.key !== 'Escape' || event.nativeEvent.isComposing) return
      event.preventDefault()
      event.stopPropagation()
      close()
    }}>
    <div className="domain-grant-row">
      {children}
      <IconButton ref={trigger} label={t(open ? 'datasets.domainAccessCollapse' : 'datasets.domainAccessAdd')} type="button" className="domain-principal-trigger"
        aria-expanded={open} aria-controls={open ? panelId : undefined} disabled={disabled}
        onClick={() => { if (open) close(); else setOpen(true) }}
        onKeyDown={(event) => {
          if (!open && event.key === 'ArrowDown') {
            event.preventDefault()
            setOpen(true)
          }
        }}>
        {open ? <ChevronUpIcon size={16} /> : <UserPlusIcon size={18} />}
      </IconButton>
    </div>
    {open ? <div id={panelId} className="domain-principal-panel">
      <div className="domain-principal-tools">
        <div className="domain-principal-filters" role="group" aria-label={t('datasets.domainAccessPrincipalType')}>
          {(['user', 'group'] as const).map((type) => <Button key={type} type="button" size="sm" variant="ghost"
            aria-pressed={kind === type} disabled={disabled} onClick={() => setKind(type)}
            icon={type === 'user' ? <UserIcon size={14} /> : <UsersIcon size={14} />}>
            {t(type === 'user' ? 'nav.users' : 'nav.groups')}
          </Button>)}
        </div>
        <div className="domain-principal-search">
          <SearchIcon size={16} className="domain-principal-search-icon" />
          <Input ref={input} type="text" aria-label={searchLabel} autoComplete="off" disabled={disabled}
            placeholder={t(kind === 'user' ? 'users.searchPlaceholder' : 'groups.searchLabel')}
            value={search} onChange={(event) => setSearch(event.target.value)}
            onKeyDown={(event) => {
              if (event.key !== 'ArrowDown' || event.nativeEvent.isComposing) return
              const first = resultButtons().find(isSelectable)
              if (first) { event.preventDefault(); first.focus() }
            }} />
          {search ? <IconButton type="button" className="domain-principal-clear" label={t('common.clear')}
            disabled={disabled} onClick={() => { setSearch(''); input.current?.focus() }}>
            <CloseIcon size={14} />
          </IconButton> : null}
        </div>
      </div>
      <div className="domain-principal-results" ref={results}>
        {loading ? <p className="domain-principal-state" role="status"><Spinner size={14} />{t('groups.searching')}</p> : null}
        {!loading && listing.isError ? <div className="domain-principal-state">
          <span role="alert">{errorText(listing.error)}</span>
          <Button type="button" size="sm" variant="ghost" disabled={disabled} onClick={() => {
            if (listing.isFetchNextPageError) void listing.fetchNextPage()
            else void listing.refetch()
          }}>{t('common.retry')}</Button>
        </div> : null}
        {!loading && !listing.isError && !options.length ?
          <p className="domain-principal-state" role="status">{t('common.nothingMatches')}</p> : null}
        {options.length ? <ul className="domain-principal-options">
          {options.map(({ grant, name, username }) => {
            const selected = chosen.has(principalKey(grant))
            return <li key={principalKey(grant)}>
              <button className="domain-principal-option" type="button" disabled={disabled}
                aria-disabled={selected || undefined} tabIndex={selected ? -1 : undefined}
                onKeyDown={onOptionKey} onClick={(event) => {
                  if (selected) return
                  const buttons = resultButtons()
                  const index = buttons.indexOf(event.currentTarget)
                  const next = buttons.slice(index + 1).find(isSelectable)
                  ;(next ?? input.current)?.focus()
                  onSelect(grant)
                }}>
                <span className="domain-principal-avatar"><PrincipalIcon size={15} /></span>
                <span className="domain-principal-identity">
                  <span className="domain-principal-name" title={name}>{name}</span>
                  {username ? <span className="domain-principal-username" title={username}>@{username}</span> : null}
                </span>
                {selected ? <span className="domain-principal-added">
                  <CheckIcon size={14} /><span>{t('datasets.domainAccessAdded')}</span>
                </span> : <PlusIcon size={15} className="domain-principal-add" />}
              </button>
            </li>
          })}
        </ul> : null}
      </div>
      {!waiting && listing.hasNextPage && !listing.isFetchNextPageError ? <div className="domain-principal-footer">
        <Button type="button" size="sm" variant="ghost" loading={listing.isFetchingNextPage}
          disabled={disabled || listing.isFetching} onClick={() => void listing.fetchNextPage()}>{t('common.loadMore')}</Button>
      </div> : null}
    </div> : null}
  </div>
}
