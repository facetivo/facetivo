import { useEffect, useId, useRef, useState } from 'react'
import { useI18n } from '@console/i18n'
import { ChevronRightIcon } from '@console/components/icons'

interface ReasoningProps {
  text: string
  active: boolean
  elapsed?: number
  stalled?: boolean
}

const Reasoning = ({ text, active, elapsed, stalled }: ReasoningProps) => {
  const { t } = useI18n()
  const [open, setOpen] = useState(active)
  const bodyId = useId()
  const touched = useRef(false)
  const body = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (touched.current) return
    setOpen(active)
  }, [active])

  useEffect(() => {
    const node = body.current
    if (!node || !active) return
    node.scrollTop = node.scrollHeight
  }, [text, active])

  if (!text.trim()) return null

  return (
    <div className="wb-reasoning" data-open={open || undefined} data-active={active || undefined} data-stalled={active && stalled || undefined}>
      <button
        type="button"
        className="wb-reasoning-head"
        aria-expanded={open}
        aria-controls={bodyId}
        onClick={() => {
          touched.current = true
          setOpen((value) => !value)
        }}
      >
        <span className="wb-reasoning-dot" aria-hidden="true" title={active && stalled ? t('workbench.reasoningStalled') : undefined} />
        <span className="wb-reasoning-label">{t('workbench.reasoning')}</span>
        {active && elapsed !== undefined ? (
          <span className="wb-reasoning-elapsed">{t('time.seconds', { n: elapsed })}</span>
        ) : null}
        <ChevronRightIcon size={13} />
      </button>
      <div className="wb-reasoning-reveal" inert={!open} aria-hidden={!open}>
        <div id={bodyId} className="wb-reasoning-body">
          <div className="wb-reasoning-text" ref={body}>{text}</div>
        </div>
      </div>
    </div>
  )
}

export default Reasoning
