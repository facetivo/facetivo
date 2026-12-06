import { spaceHref } from '../../state/space'

export const externalToolKeys = {
  connections: (group: string) => ['external-tools', 'connections', group] as const,
  catalog: (group: string) => ['external-tools', 'catalog', group] as const,
  identities: (group: string) => ['external-tools', 'identities', group] as const,
  authorizations: ['external-tools', 'authorizations'] as const,
}

export function externalToolsPath(group: string, id?: string) {
  return spaceHref(group, '/external-tools' + (id ? '/' + encodeURIComponent(id) : ''))
}
