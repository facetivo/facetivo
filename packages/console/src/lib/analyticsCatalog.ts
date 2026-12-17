// Stable keys are shared by the tracker, the admin labels and the ingest allowlist.
export const pages = [
  'conversation_new', 'conversation', 'history', 'dataset_list',
  'dataset', 'dataset_sql', 'dashboard_list', 'dashboard',
  'dashboard_edit', 'dashboard_preview', 'panel_editor', 'prometheus_editor',
  'document_list', 'document', 'document_edit', 'agent',
  'agent_list', 'agent_entry', 'connector', 'trigger',
  'integration_run', 'external_tool', 'handbook', 'preset',
  'member', 'settings', 'help', 'other',
] as const

export const actions = [
  'chat.send', 'chat.stop', 'chat.artifact.open', 'chat.share',
  'dataset.create', 'dataset.update', 'dataset.delete', 'dataset.preview',
  'dataset.relation.add', 'dataset.relation.remove', 'dataset.columns', 'dataset.measures',
  'dataset.definitions', 'dataset.about', 'dataset.field', 'dataset.analysis',
  'dataset.analyzeField', 'analysis.preview', 'analysis.condition', 'analysis.sql',
  'analysis.dashboard', 'analysis.document', 'analysis.insert', 'sql.run',
  'sql.cancel', 'sql.history', 'sql.insert', 'sql.scope',
  'dashboard.create', 'dashboard.delete', 'dashboard.save', 'dashboard.publish',
  'dashboard.export', 'dashboard.filter.add', 'dashboard.filter.remove', 'dashboard.filter.apply',
  'dashboard.filter.clear', 'panel.create', 'panel.update', 'panel.edit',
  'panel.remove', 'panel.copy', 'panel.paste', 'document.create',
  'document.delete', 'document.publish', 'agent.create', 'agent.update',
  'analysis.dimension', 'analysis.measure', 'chart.sql', 'chart.refresh',
  'chart.legend', 'chart.rows', 'chart.csv', 'chart.image',
  'document.edit', 'document.history', 'document.read', 'trigger.create',
  'trigger.update', 'trigger.delete', 'trigger.test', 'run.retry',
  'delivery.retry',
  'agent.run', 'connector.create', 'connector.delete', 'connector.createAgent',
  'space.create', 'member.invite', 'space.settings.save', 'space.settings.trust',
] as const

export type Page = typeof pages[number]
export type UiTarget = typeof actions[number]
