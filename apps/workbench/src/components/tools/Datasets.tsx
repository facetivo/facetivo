import { useI18n, type I18n } from '@console/i18n'
import { flag, list, object, text } from './shared'

function fields(value: unknown): Record<string, unknown>[] {
  return list(value).map(object).filter((field) => text(field.name) || text(field.type))
}

function DatasetFields({ rows, t }: { rows: Record<string, unknown>[]; t: I18n['t'] }) {
  return <ul className="tool-dataset-fields">
    {rows.map((row, index) => {
      const name = text(row.name)
      const type = text(row.type)
      const expression = text(row.expression)
      const children = fields(row.fields)
      const element = object(row.element)
      const key = object(row.key)
      const value = object(row.value)
      if (text(element.type)) children.push({ ...element, name: t('datasets.schemaElement') })
      if (text(key.type)) children.push({ ...key, name: t('datasets.schemaKey') })
      if (text(value.type)) children.push({ ...value, name: t('datasets.schemaValue') })
      const description = text(row.description)
      const uses = [
        flag(row.show) && t('datasets.dimension'),
        flag(row.filter) && t('datasets.filterable'),
        flag(row.aggregate) && t('datasets.aggregatable'),
        flag(row.time) && t('datasets.temporal'),
      ].filter(Boolean)
      return <li key={`${name}:${index}`}>
        <div className="tool-dataset-field"><code>{name}</code>{type ? <span>{type}</span> : null}
          {uses.length ? <span>{uses.join(' · ')}</span> : null}
        </div>
        {description ? <p className="tool-dataset-description">{description}</p> : null}
        {expression ? <pre className="wb-call-pre">{expression}</pre> : null}
        {children.length ? <details><summary>{t('tools.items', { count: children.length })}</summary>
          <DatasetFields rows={children} t={t} />
        </details> : null}
      </li>
    })}
  </ul>
}

export function DatasetDescription({ result }: { result: Record<string, unknown> }) {
  const { t } = useI18n()
  const columns = fields(result.columns)
  const measures = fields(result.measures)
  const definitions = fields(result.dataDefinitions)
  const name = text(result.name) ?? text(result.slug)
  if (!name && !columns.length && !measures.length && !definitions.length) return null
  const description = text(result.description)
  return <div className="tool-dataset">
    {name ? <strong className="tool-dataset-name">{name}</strong> : null}
    {description ? <p className="tool-dataset-description">{description}</p> : null}
    {columns.length ? <details className="tool-dataset-section" open><summary>{t('datasets.tabColumns')} · {columns.length}</summary>
      <DatasetFields rows={columns} t={t} />
    </details> : null}
    {measures.length ? <details className="tool-dataset-section"><summary>{t('datasets.tabMeasures')} · {measures.length}</summary>
      <DatasetFields rows={measures} t={t} />
    </details> : null}
    {definitions.length ? <details className="tool-dataset-section" open><summary>{t('datasets.dataDefinitions')} · {definitions.length}</summary>
      <ul className="tool-dataset-fields">
        {definitions.map((definition) => {
          const name = text(definition.name)
          if (!name) return null
          const reference = `@${name}` + (typeof definition.version === 'number' ? `#${definition.version}` : '')
          const expression = text(definition.expression)
          const description = text(definition.description)
          return <li key={reference}><details>
            <summary title={reference}>{reference}</summary>
            {description ? <p className="tool-dataset-description">{description}</p> : null}
            {expression ? <pre className="wb-call-pre">{expression}</pre> : null}
          </details></li>
        })}
      </ul>
    </details> : null}
  </div>
}
