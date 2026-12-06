import { useI18n } from '@console/i18n'
import { object, text } from './shared'
import { QueryRequest, QueryResponse, queryResultPayload, queryStatement } from './QueryResult'
import { DashboardView, DocumentListView, DocumentView } from './Documents'
import { BriefView, ContextView, NoteView, ObjectView, PresetView } from './Records'
import { hasShape, ShapeView, shapeFields } from './Shape'
import { DatasetDescription } from './Datasets'
import { isPrometheusResult, PrometheusDiscoveryView, PrometheusResultView } from './PrometheusResult'

/**
 * How a tool's result is shown depends on what the tool is, not on what JSON it happens to return: a
 * query is a statement and a table, a saved page is a title and a body. Anything without a view falls
 * back to the generic one, and every view keeps the raw JSON one click away in the panel below it.
 */
export interface ToolViewProps {
  name?: string
  result: Record<string, unknown>
  onOpenPage?: (reference: string) => void
  onOpenDashboard?: (id: string, groupId?: string | null) => void
}

const isDatasetQuery = (name?: string) => name === 'dataset_ask' || name === 'dataset_preview'
const isDatasetDescription = (name: string | undefined, result: Record<string, unknown>) =>
  name === 'dataset_describe' && [result.columns, result.measures, result.dataDefinitions].some(Array.isArray)

/** Whether a domain view exists for this result — the caller uses it to decide what else to show. */
export function hasToolView(name: string | undefined, result: Record<string, unknown>): boolean {
  if (Object.keys(result).length === 0) return false
  if (name?.startsWith('external_')) return false
  // A payload with a shape is drawn by the generic view, so its JSON is folded like any other.
  if (name === 'prometheus_query' && isPrometheusResult(result)) return true
  if ((name === 'prometheus_list' && Array.isArray(result.connections)) ||
    (name === 'prometheus_metrics' && Array.isArray(result.names))) return true
  if (hasShape(result)) return true
  if (queryResultPayload(result) || isDatasetDescription(name, result)) return true
  return [
    'document_read',
    'document_create',
    'document_update',
    'document_insert',
    'document_replace',
    'document_list',
    'dashboard_read',
    'dashboard_create',
    'dashboard_update',
    'dashboard_list',
    'preset_list',
    'preset_install',
    'preset_drop',
    'brief_search',
    'brief_read',
    'note_search',
    'note_put',
    'note_forget',
    'context',
  ].includes(name ?? '')
}

/**
 * What was asked, in the terms it was asked in: a dataset query as the statement the model wrote,
 * a page or a preset as the target it names. Never the raw payload — that is evidence, not the ask.
 */
export function ToolRequestView({ name, request }: { name?: string; request: unknown }) {
  const { t } = useI18n()
  if (name?.startsWith('external_')) return null
  const input = object(typeof request === 'string' ? safe(request) : request)

  if (isDatasetQuery(name) && queryStatement(input)) return <QueryRequest input={input} />
  if (name?.startsWith('prometheus_')) {
    const value = text(name === 'prometheus_metrics' ? input.search : input.expression)
    return value ? <pre className="wb-call-pre"><code>{value}</code></pre> : null
  }
  if (shapeFields(input)) return <ShapeView result={input} fallbackLabel={t('workbench.request')} />

  const target = text(input.slug) ?? text(input.key)
  if (!target) return null
  if (!name?.startsWith('document_') && !name?.startsWith('preset_')) return null
  return (
    <div className="tool-ask">
      <span className="tool-ask-label">{t('workbench.request')}</span>
      <code className="tool-key">{target}</code>
    </div>
  )
}

/** Whether a request has a view of its own; the caller uses it to decide about the raw payload. */
export function hasRequestView(name: string | undefined, request: unknown): boolean {
  if (name?.startsWith('external_')) return false
  const input = object(typeof request === 'string' ? safe(request) : request)
  if (isDatasetQuery(name) && queryStatement(input)) return true
  if (name?.startsWith('prometheus_')) return Boolean(text(name === 'prometheus_metrics' ? input.search : input.expression))
  if (shapeFields(input)) return true
  if (!name?.startsWith('document_') && !name?.startsWith('preset_')) return false
  return Boolean(text(input.slug) ?? text(input.key))
}

function safe(value: string): unknown {
  try {
    return JSON.parse(value)
  } catch {
    return value
  }
}

export function ToolResultView({ name, result, onOpenPage, onOpenDashboard }: ToolViewProps) {
  const { t } = useI18n()
  if (Object.keys(result).length === 0 || name?.startsWith('external_')) return null
  const open = onOpenPage

  if (name === 'prometheus_query' && isPrometheusResult(result)) {
    return <PrometheusResultView result={result} name={text(result.name)} />
  }
  if ((name === 'prometheus_list' && Array.isArray(result.connections)) ||
    (name === 'prometheus_metrics' && Array.isArray(result.names))) {
    return <PrometheusDiscoveryView name={name} result={result} />
  }
  const answer = queryResultPayload(result)
  if (answer) {
    return <QueryResponse result={answer} />
  }
  if (isDatasetDescription(name, result)) {
    return <DatasetDescription result={result} />
  }

  switch (name) {
    case 'document_read':
    case 'document_create':
    case 'document_update':
    case 'document_insert':
    case 'document_replace':
      return <DocumentView result={result} onOpen={open} />
    case 'document_list':
      return <DocumentListView result={result} onOpen={open} />
    case 'dashboard_read':
    case 'dashboard_list':
      return <DashboardView result={result} onOpen={onOpenDashboard} />
    case 'dashboard_create':
    case 'dashboard_update':
      return <DashboardView result={result} />
    case 'preset_list':
    case 'preset_install':
    case 'preset_drop':
      return <PresetView result={result} />
    case 'brief_search':
    case 'brief_read':
      return <BriefView result={result} />
    case 'note_search':
    case 'note_put':
    case 'note_forget':
      return <NoteView result={result} />
    case 'object_put':
      return <ObjectView result={result} />
    case 'context':
      return <ContextView result={result} />
    default:
      return hasShape(result) ? <ShapeView result={result} fallbackLabel={t('workbench.result')} /> : null
  }
}
