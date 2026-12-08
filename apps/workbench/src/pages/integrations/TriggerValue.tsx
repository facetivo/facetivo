import { useId, type ReactNode } from 'react'
import { InfoTip } from '@console/components/ui'

export function TriggerValue({ label, help, children, multiline, wide }: {
  label: string; help?: string; children?: ReactNode; multiline?: boolean; wide?: boolean
}) {
  const labelId = useId()
  return <div className={wide ? 'field integration-span' : 'field'} role="group" aria-labelledby={labelId}>
    <div className="heading-with-info">
      <span id={labelId} className="field-label">{label}</span>
      {help && <InfoTip label={label}>{help}</InfoTip>}
    </div>
    <div className="trigger-value" data-multiline={multiline || undefined}>
      {children ?? <span className="field-hint">—</span>}
    </div>
  </div>
}
