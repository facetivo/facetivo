import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { ClockIcon, SearchIcon } from '@console/components/icons'
import { ResourceSearch } from '@console/components/ResourceSearch'
import { Button, Modal, Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { useDirectoryQuery } from '../../paging'
import { useSpace } from '../../state/space'
import { useAuth } from '@console/state/auth'
import { hasConversationDraft } from '../chat/state/conversationDraft'
import { useConversations } from '../chat/state/useConversations'

export function ConversationSearch() {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const trigger = useRef<HTMLButtonElement>(null)
  const title = t('workbench.findConversation')
  useEffect(() => {
    const shortcut = (event: KeyboardEvent) => {
      if (event.defaultPrevented || event.isComposing || event.repeat || event.altKey || event.shiftKey ||
        !(event.metaKey || event.ctrlKey) || event.key.toLowerCase() !== 'k') return
      // Leave shortcuts in editors, open menus and modal layers to their owners.
      if (event.target instanceof Element && event.target.closest('input, textarea, select, [contenteditable], [role="menu"], [role="dialog"]')) return
      if (trigger.current?.closest('[inert]') || document.querySelector('[aria-modal="true"]')) return
      event.preventDefault()
      setOpen(true)
    }
    document.addEventListener('keydown', shortcut)
    return () => document.removeEventListener('keydown', shortcut)
  }, [])
  return <>
    <button type="button" ref={trigger} className="wb-search-trigger" title={title} aria-label={title}
      aria-haspopup="dialog" aria-keyshortcuts="Meta+K Control+K" onClick={() => setOpen(true)}>
      <SearchIcon size={17} /><span>{title}</span>
      <kbd aria-hidden="true">{/Mac|iPhone|iPad/.test(navigator.userAgent) ? '⌘ K' : 'Ctrl K'}</kbd>
    </button>
    {open && <SearchDialog title={title} close={() => setOpen(false)} />}
  </>
}

function SearchDialog({ title, close }: { title: string; close: () => void }) {
  const { t, relative, errorText } = useI18n()
  const space = useSpace()
  const { user } = useAuth()
  const scope = `${user?.id}:${space.key}`
  const input = useRef<HTMLInputElement>(null)
  const [search, setSearch] = useState('')
  const term = useDirectoryQuery(search)
  const history = useConversations(term)
  const pending = history.isPending || term !== search.trim()
  const threads = history.data?.pages.flatMap((page) => page.items) ?? []

  return <Modal open title={title} description={space.group?.name ?? t('spaces.personal')} onClose={close} initialFocusRef={input}>
    <div className="wb-conversation-search" role="search" aria-label={title} onKeyDown={(event) => {
      if (event.nativeEvent.isComposing || event.defaultPrevented) return
      const links = Array.from(event.currentTarget.querySelectorAll('a'))
      const index = links.findIndex((link) => link === event.target)
      if (event.target !== input.current && index === -1) return
      if (event.key === 'ArrowDown' && links[index + 1]) links[index + 1].focus()
      else if (event.key === 'ArrowUp' && index >= 0) (links[index - 1] ?? input.current)?.focus()
      else if (event.key === 'Enter' && index === -1 && links.length === 1) links[0].click()
      else return
      event.preventDefault()
    }}>
      <ResourceSearch inputRef={input} label={title} placeholder={t('workbench.searchHistory')} value={search} onChange={setSearch} />
      {pending ? <p role="status"><Spinner />{t('workbench.resourcesWait')}</p> : <>
        {!term && threads.length > 0 && <h3>{t('workbench.recentConversations')}</h3>}
        {!history.isError && !threads.length && <p role="status">{t(term ? 'common.nothingMatches' : 'workbench.emptyDescription')}</p>}
        {threads.map((item) => <Link key={item.id} to={space.href(`/c/${encodeURIComponent(item.id)}`)} title={item.title}>
          <ClockIcon size={16} /><span>{item.title}</span>
          {hasConversationDraft(scope, item.id) && <span className="wb-draft-label">{t('workbench.unsentDraft')}</span>}
          <time dateTime={item.updatedAt}>{relative(item.updatedAt)}</time>
        </Link>)}
        {history.isError && <p role="alert">{errorText(history.error)}</p>}
        {(history.hasNextPage || history.isError) && <Button size="sm" loading={history.isFetching}
          onClick={() => void (history.isError && !history.isFetchNextPageError ? history.refetch() : history.fetchNextPage())}>
          {t(history.isError ? 'workbench.loadRetry' : 'workbench.loadMore')}
        </Button>}
      </>}
    </div>
  </Modal>
}
