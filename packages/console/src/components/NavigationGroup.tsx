import { Children, type ReactNode } from 'react'

/** Group names remain available when the sidebar shows icons only. */
export function NavigationGroup({ label, children, footer }: {
  label?: string
  children: ReactNode
  footer?: boolean
}) {
  return <div className="nav-group" data-footer={footer || undefined}
    role={label ? 'group' : undefined} aria-label={label}>
    {label && <div className="nav-group-heading" aria-hidden="true">{label}</div>}
    <ul role="list">{Children.map(children, (link) => link && <li>{link}</li>)}</ul>
  </div>
}
