import { FunnelIcon } from '@console/components/icons'
import { IconButton, Input, Menu } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { fieldDeclaresUsage, fieldUsageLabels, type DatasetFieldNode } from './fieldMetadata'
import './dataset-fields.css'

const roles = {
  ...fieldUsageLabels,
  computed: 'sql.computedColumns',
  measure: 'datasets.tabMeasures',
  definition: 'datasets.dataDefinitions',
} as const

export type FieldCatalogKind = 'all' | keyof typeof roles
const kinds: FieldCatalogKind[] = ['all', ...Object.keys(roles) as (keyof typeof roles)[]]

export function acceptsCatalogColumn(node: DatasetFieldNode, kind: FieldCatalogKind) {
  if (kind === 'all') return true
  if (kind === 'measure' || kind === 'definition') return false
  return kind === 'computed' ? node.role !== 'key' && Boolean(node.column.expression) : fieldDeclaresUsage(node, kind)
}

export function FieldCatalogFilter({ search, kind, onSearch, onKind }: {
  search: string
  kind: FieldCatalogKind
  onSearch: (search: string) => void
  onKind: (kind: FieldCatalogKind) => void
}) {
  const { t } = useI18n()
  const label = (value: FieldCatalogKind) => t(value === 'all' ? 'sql.allFields' : roles[value])
  const filterLabel = `${t('sql.fieldKind')} · ${label(kind)}`

  return <div className="dataset-field-catalog-search">
    <Input aria-label={t('datasets.content.searchFields')} placeholder={t('datasets.content.searchFields')}
      value={search} onChange={(event) => onSearch(event.target.value)} />
    <Menu label={t('sql.fieldKind')} panelWidth={176}
      trigger={<IconButton label={filterLabel} aria-label={filterLabel} data-filter-active={kind !== 'all' || undefined}>
        <FunnelIcon size={15} />
      </IconButton>}
      items={kinds.map((value) => ({ label: label(value), checked: kind === value, onSelect: () => onKind(value) }))} />
  </div>
}
