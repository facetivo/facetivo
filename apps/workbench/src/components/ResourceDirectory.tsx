import { useId, type ComponentProps, type ReactNode, type UIEventHandler } from 'react'
import { Link, useLocation } from 'react-router-dom'
import { Button, Spinner } from '@console/components/ui'
import { SearchIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { PanelSearch } from '../pages/shell/Pane'
import './resource-directory.css'

/** Search leads the toolbar in both the full-page directory and its sidebar. */
export function DirectoryToolbar({ controls, ...search }: Omit<ComponentProps<typeof PanelSearch>, 'icon'> & {
  controls?: ReactNode
}) {
  return <div className="resource-directory-tools" data-has-controls={controls ? true : undefined}>
    <PanelSearch {...search} icon={<SearchIcon size={15} />} />
    {controls}
  </div>
}

interface DirectoryResultsProps {
  count?: number
  pending: boolean
  error?: string
  onRetry: () => void
  empty?: string
  columns?: { name: string; detail?: string; meta: string }
  onScroll?: UIEventHandler<HTMLDivElement>
  children: ReactNode
}

export function ResourceDirectory({ label, search, onSearch, placeholder, ...results }: DirectoryResultsProps & {
  label: string
  search: string
  onSearch: (value: string) => void
  placeholder: string
}) {
  const { columns, count, pending, error } = results
  return <div className="resource-directory">
    <DirectoryToolbar value={search} onChange={onSearch} placeholder={placeholder}
      controls={!columns && !pending && !error && count !== undefined
        ? <span className="resource-directory-count" aria-label={`${label} (${count})`}>{count}</span> : null} />
    <DirectoryResults {...results} />
  </div>
}

export function DirectoryResults({ columns, count, pending, error, onRetry, empty, onScroll, children }: DirectoryResultsProps) {
  const { t } = useI18n()
  return <div className="wb-pane-scroll resource-directory-list" data-columns={columns && (columns.detail ? 3 : 2)} aria-busy={pending} onScroll={onScroll}>
    {columns ? <div className="resource-directory-head">
      <span>{columns.name}{!pending && !error && count !== undefined ? <span className="resource-directory-count"> · {count}</span> : null}</span>
      {columns.detail ? <span>{columns.detail}</span> : null}
      <span>{columns.meta}</span>
    </div> : null}
    {pending ? <div className="wb-blank" role="status"><Spinner /></div> : null}
    {error ? <div role="alert" className="wb-pane-empty">{error} <Button size="sm" onClick={onRetry}>{t('workbench.loadRetry')}</Button></div> : null}
    {!pending && !error && empty ? <p className="wb-pane-empty" role="status">{empty}</p> : null}
    {columns && !pending && !error && count !== undefined ? <p className="resource-directory-mobile-count">{t('workbench.resultCount', { count })}</p> : null}
    {children}
  </div>
}

export function ResourceDirectoryLink({ href, current, name, icon, tag, detail, meta, title }: {
  href: string
  current?: boolean
  name: string
  icon: ReactNode
  tag?: string
  /** Additional context fits in the full-width directory. */
  detail?: string
  meta?: ReactNode
  title?: string
}) {
  const location = useLocation()
  const id = useId()
  const description = [tag && id + '-tag', detail && id + '-detail', meta != null && id + '-meta'].filter(Boolean).join(' ')
  return <Link to={current ? location.pathname + location.search + location.hash : href} replace={current}
    state={current ? { ...location.state, workPaneList: undefined } : undefined}
    className={`wb-row resource-directory-row${current ? ' wb-row-on' : ''}`} aria-current={current ? 'page' : undefined}
    aria-label={name} aria-describedby={description || undefined} title={title ?? name}>
    <span className="wb-row-icon" aria-hidden="true">{icon}</span>
    <span className="resource-directory-name"><span className="wb-row-name">{name}</span>
      {tag ? <span id={id + '-tag'} className="resource-directory-tag">{tag}</span> : null}
    </span>
    {detail ? <span id={id + '-detail'} className="resource-directory-detail">{detail}</span> : null}
    {meta != null ? <span id={id + '-meta'} className="resource-directory-meta">{meta}</span> : null}
  </Link>
}
