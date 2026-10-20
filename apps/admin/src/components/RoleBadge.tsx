import { useRoles } from '../state/roles'
import type { RoleKey } from '@console/types'

// The label is server data, so it comes from the role catalog instead of a
// local lookup. The shared component kit stays free of role data for that
// reason; this badge is the one place that needs it.
export function RoleBadge({ role }: { role: RoleKey }) {
  const { name } = useRoles()
  return <span className={`badge badge-role-${role}`}>{name(role)}</span>
}
