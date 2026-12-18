import type { Ref } from 'react'
import { Link, type LinkProps } from 'react-router-dom'
import { useIconHint } from '../IconHints'
import { ArrowUpRightIcon } from '../icons'
import './workspace-link.css'

export function SQLWorkspaceLink({ to, state, label, hint, ref }: Pick<LinkProps, 'to' | 'state'> & {
  label: string
  hint?: string
  ref?: Ref<HTMLAnchorElement>
}) {
  const tooltip = useIconHint(label, hint)
  return <Link ref={ref} className="sql-workspace-link" to={to} state={state} aria-label={label} {...tooltip}>
    SQL <ArrowUpRightIcon size={15} />
  </Link>
}
