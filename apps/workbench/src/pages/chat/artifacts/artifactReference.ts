import { inlineTags } from '@console/lib/inlineTags'
import { shortWorkspaceID, workspaceRouteID } from '../../../routing/workspaceUrl'

export interface ArtifactReference {
  kind: 'document' | 'dashboard'
  id: string
}

const dashboardPrefix = 'dashboard:'
const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

export function artifactAddress(artifact: ArtifactReference): string {
  return artifact.kind === 'dashboard' ? `${dashboardPrefix}${shortWorkspaceID(artifact.id)}` : artifact.id
}

export function artifactAt(address?: string | null): ArtifactReference | null {
  if (!address) return null
  if (address.startsWith(dashboardPrefix)) {
    const id = workspaceRouteID(address.slice(dashboardPrefix.length))
    return uuid.test(id) ? { kind: 'dashboard', id } : null
  }
  return { kind: 'document', id: address }
}

export function sameArtifact(left: ArtifactReference | null, right: ArtifactReference | null): boolean {
  return left?.kind === right?.kind && left?.id === right?.id
}

function dashboardMarker(content: string) {
  const marker = inlineTags(content).at(-1)
  if (marker?.tag !== 'dashboard' || !uuid.test(marker.value) || content.slice(marker.end).trim() ||
    (marker.start > 0 && content[marker.start - 1] !== '\n')) return null
  return marker
}

export function messageDashboard(content: string): ArtifactReference | null {
  const marker = dashboardMarker(content)
  if (!marker) return null
  return { kind: 'dashboard', id: marker.value.toLowerCase() }
}

export function withoutMessageDashboard(content: string): string {
  const marker = dashboardMarker(content)
  return marker ? content.slice(0, marker.start).trimEnd() : content
}

export function withMessageDashboard(content: string, artifact: ArtifactReference | null): string {
  return artifact?.kind === 'dashboard' ? `${withoutMessageDashboard(content)}\n\n[[dashboard:${artifact.id}]]` : content
}
