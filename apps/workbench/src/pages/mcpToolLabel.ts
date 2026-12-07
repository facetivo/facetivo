import type { MessageKey } from '@console/i18n'
import type { MCPWorkspace } from '@console/lib/api'

const builtinTools = new Map<string, MessageKey>([
  ['ask_user', 'mcp.tool.ask_user'],
  ['brief_read', 'mcp.tool.brief_read'],
  ['brief_search', 'mcp.tool.brief_search'],
  ['channel_send', 'mcp.tool.channel_send'],
  ['context', 'mcp.tool.context'],
  ['dashboard_create', 'mcp.tool.dashboard_create'],
  ['dashboard_list', 'mcp.tool.dashboard_list'],
  ['dashboard_read', 'mcp.tool.dashboard_read'],
  ['dashboard_update', 'mcp.tool.dashboard_update'],
  ['dataset_ask', 'mcp.tool.dataset_ask'],
  ['dataset_describe', 'mcp.tool.dataset_describe'],
  ['dataset_list', 'mcp.tool.dataset_list'],
  ['dataset_reference', 'mcp.tool.dataset_reference'],
  ['document_edit', 'mcp.tool.document_edit'],
  ['document_insert', 'mcp.tool.document_insert'],
  ['document_list', 'mcp.tool.document_list'],
  ['document_read', 'mcp.tool.document_read'],
  ['document_write', 'mcp.tool.document_write'],
  ['memory_forget', 'mcp.tool.memory_forget'],
  ['memory_put', 'mcp.tool.memory_put'],
  ['memory_search', 'mcp.tool.memory_search'],
  ['note_forget', 'mcp.tool.note_forget'],
  ['note_put', 'mcp.tool.note_put'],
  ['note_search', 'mcp.tool.note_search'],
  ['object_put', 'mcp.tool.object_put'],
  ['preset_drop', 'mcp.tool.preset_drop'],
  ['preset_install', 'mcp.tool.preset_install'],
  ['preset_list', 'mcp.tool.preset_list'],
  ['prometheus_list', 'mcp.tool.prometheus_list'],
  ['prometheus_metrics', 'mcp.tool.prometheus_metrics'],
  ['prometheus_query', 'mcp.tool.prometheus_query'],
  ['tool_schema', 'mcp.tool.tool_schema'],
])

export function mcpToolLabel(tool: MCPWorkspace['tools'][number], translate: (key: MessageKey) => string) {
  const builtin = builtinTools.get(tool.name)
  if (builtin) return { name: translate(builtin) }
  if (tool.name.startsWith('external_')) {
    // A published connection supplies its operation title, optionally followed by its description.
    const separator = tool.description.indexOf(' — ')
    if (separator > 0) return { name: tool.description.slice(0, separator), description: tool.description.slice(separator + 3), external: true }
    return { name: tool.description || tool.name, external: true }
  }
  return { name: tool.name, description: tool.description }
}
