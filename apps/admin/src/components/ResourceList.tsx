import type { ComponentProps } from 'react'
import { ChevronDownIcon, ClearFiltersIcon, PlusIcon } from '@console/components/icons'
import { IconButton } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import './resource-list.css'

export { ResourceSearch } from '@console/components/ResourceSearch'

type CreateProps = Pick<ComponentProps<typeof IconButton>, 'label' | 'disabled' | 'onClick' | 'title' | 'children'>

export function ResourceCreate({ children, ...props }: CreateProps) {
  return <IconButton type="button" className="resource-create" aria-haspopup="dialog" {...props}>
    {children ?? <PlusIcon size={18} />}
  </IconButton>
}

export function ClearFilters({ active, onClear }: { active: boolean; onClear: () => void }) {
  const { t } = useI18n()
  return <IconButton type="button" className="filter-clear" label={t('common.clearFilters')}
    disabled={!active} onClick={onClear}>
    <ClearFiltersIcon size={16} />
  </IconButton>
}

interface SortHeaderProps {
  label: string
  column: string
  sort: string
  order: 'asc' | 'desc'
  onSort: (column: string) => void
  className?: string
}

export function SortHeader({ label, column, sort, order, onSort, className }: SortHeaderProps) {
  return <th scope="col" className={className} aria-sort={sort === column
    ? (order === 'asc' ? 'ascending' : 'descending') : undefined}>
    <button type="button" className="sort-button" onClick={() => onSort(column)}>
      {label}<ChevronDownIcon size={12} />
    </button>
  </th>
}

interface Resource {
  name: string
  slug?: string
}

export function ResourceIdentity({ name, slug }: Resource) {
  return (
    <span className="admin-resource-identity">
      <span className="access-row-name admin-resource-name">{name}</span>
      {slug && slug !== name ? <span className="admin-resource-slug">{slug}</span> : null}
    </span>
  )
}
