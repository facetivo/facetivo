import type { MessageKey } from '@console/i18n/locales'
import type { ChannelBinding, Connector } from '@console/types'
import { spaceHref } from '../../state/space'

export const integrationTabs = ['connections', 'triggers', 'runs'] as const
export type IntegrationTab = typeof integrationTabs[number]
export const integrationKeys = { index: (group: string) => ['integrations', group] as const, runs: (group: string) => ['integration-runs', group] as const, run: (group: string, id: string) => ['integration-run', group, id] as const,
  outbound: (group: string, kind: 'agent' | 'conversation' | 'draft', id: string) => ['outbound-channels', group, kind, id] as const }

export const wecomReplyLabels = {
  off: 'integrations.replyOff',
  tool: 'integrations.replyTool',
  assistant: 'integrations.replyAssistant',
} as const

export const variableLabels = {
  scheduledAt: 'integrations.variableScheduledAt',
  text: 'integrations.variableText',
  chatType: 'integrations.variableChatType',
} as const

export function wecomReplyMode(binding: Pick<ChannelBinding, 'outboundEnabled' | 'replyMode'>): keyof typeof wecomReplyLabels {
  return binding.replyMode ?? (binding.outboundEnabled ? 'tool' : 'off')
}

export function outboundConnectionState(connection?: Connector): MessageKey | undefined {
  if (!connection) return undefined
  if (!connection.enabled) return 'integrations.connectionDisabled'
  if (connection.kind === 'wecom' && connection.status !== 'connected') return `connector.status.${connection.status}`
}

export function integrationPath(group: string, tab: IntegrationTab, id?: string) {
  return spaceHref(group, `/integrations/${tab}${id ? '/' + encodeURIComponent(id) : ''}`)
}

export function newInboundTriggerPath(group: string, kind: 'webhook' | 'wecom', connectionId: string) {
  return integrationPath(group, 'triggers') + '?' + new URLSearchParams({ create: kind, connectionId })
}

export function wecomChatFilter(condition: ChannelBinding['condition']): MessageKey | undefined {
  if (condition?.field !== 'chatType') return
  if (condition.equals === 'single') return 'integrations.testChatSingle'
  if (condition.equals === 'group') return 'integrations.testChatGroup'
  return 'integrations.invalidChatType'
}

export function triggerConnectionState(binding: Pick<ChannelBinding, 'kind' | 'enabled' | 'connectionId' | 'condition'>,
  connector?: { enabled: boolean; status: string }): MessageKey {
  if ((binding.kind === 'wecom' || binding.kind === 'webhook') && !binding.connectionId) return 'integrations.connectionMissing'
  if (!binding.enabled) return 'integrations.disabled'
  if (binding.kind === 'wecom' && wecomChatFilter(binding.condition) === 'integrations.invalidChatType') return 'integrations.invalidChatType'
  if (binding.kind === 'wecom' && connector) {
    if (!connector.enabled) return 'integrations.connectionDisabled'
    if (connector.status !== 'connected') return 'integrations.connectionOffline'
  }
  return 'integrations.active'
}

export function runState(status: string): MessageKey | undefined {
  if (['queued', 'running', 'waiting', 'completed', 'failed', 'skipped', 'cancelled', 'interrupted', 'pending', 'accepted', 'ok', 'sending', 'sent', 'submitted', 'unavailable'].includes(status)) {
    return `integrations.status.${status}` as MessageKey
  }
}

export function deliveryState(status: string | undefined): MessageKey {
  switch (status) {
    case 'test': return 'integrations.deliveryTest'
    case 'not_sent': return 'integrations.deliveryNone'
    case 'sent': return 'integrations.status.sent'
    case 'failed': return 'integrations.status.failed'
    case 'sending': return 'integrations.status.sending'
    case 'mixed': return 'integrations.deliveryMixed'
    default: return 'integrations.deliveryUnconfirmed'
  }
}
