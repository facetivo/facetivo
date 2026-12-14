import { CloseIcon, FunnelIcon } from '@console/components/icons'
import { IconButton, Input, Menu } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { fieldDeclaresUsage, fieldUsageLabels, type DatasetFieldNode } from './fieldMetadata'
import './dataset-fields.css'

const columns = {
  ...fieldUsageLabels,
  computed: 'sql.computedColumns',
  unlabeled: 'datasets.unlabeled',
} as const

const roles = {
  ...columns,
  measure: 'datasets.tabMeasures',
  definition: 'datasets.dataDefinitions',
} as const

export type FieldCatalogKind = 'all' | keyof typeof roles
const kinds: FieldCatalogKind[] = ['all', ...Object.keys(roles) as (keyof typeof roles)[]]

export function acceptsCatalogColumn(node: Pick<DatasetFieldNode, 'column' | 'role'>, kind: FieldCatalogKind) {
  if (kind === 'all') return true
  if (kind === 'measure' || kind === 'definition') return false
  if (kind === 'unlabeled') return !node.role && !Object.values(node.column.labels ?? {}).some((value) => value.trim())
  return kind === 'computed' ? node.role !== 'key' && Boolean(node.column.expression) : fieldDeclaresUsage(node, kind)
}

export function FieldCatalogKindMenu({ kind, onKind, columnsOnly }: {
  kind: FieldCatalogKind
  onKind: (kind: FieldCatalogKind) => void
  columnsOnly?: boolean
}) {
  const { t } = useI18n()
  const label = (value: FieldCatalogKind) => t(value === 'all' ? 'sql.allFields' : roles[value])
  const filterLabel = `${t('sql.fieldKind')} · ${label(kind)}`
  const options = columnsOnly ? kinds.filter((one) => one === 'all' || one in columns) : kinds
  return <>
    {columnsOnly && kind !== 'all' ? <button className="dataset-column-filter" type="button"
      aria-label={t('datasets.removeFieldFilter', { name: label(kind) })} onClick={() => onKind('all')}>
      <span>{label(kind)}</span><CloseIcon size={12} />
    </button> : null}
    <Menu label={t('sql.fieldKind')} panelWidth={190}
      trigger={<IconButton type="button" label={filterLabel} aria-label={filterLabel} data-filter-active={kind !== 'all' || undefined}>
        <FunnelIcon size={15} />
      </IconButton>}
      items={options.map((value) => ({ label: label(value), checked: kind === value, onSelect: () => onKind(value) }))} />
  </>
}

export function FieldCatalogFilter({ search, kind, onSearch, onKind }: {
  search: string
  kind: FieldCatalogKind
  onSearch: (search: string) => void
  onKind: (kind: FieldCatalogKind) => void
}) {
  const { t } = useI18n()
  return <div className="dataset-field-catalog-search">
    <Input aria-label={t('datasets.content.searchFields')} placeholder={t('datasets.content.searchFields')}
      value={search} onChange={(event) => onSearch(event.target.value)} />
    <FieldCatalogKindMenu kind={kind} onKind={onKind} />
  </div>
}
