import { useEffect, useRef, useState } from 'react'
import { useI18n } from '@console/i18n'
import { NotePenIcon } from '@console/components/icons'
import Markdown from '../../../components/content/Markdown'

// How long the pointer may be away before the summary closes. Without it, crossing the gap
// between the line and the panel — or leaving the line for a moment on the way down — closes it
// before the reader gets there, which is what makes a hover panel feel hostile.
const CLOSE_DELAY = 180

type Props = {
  // The summary, once it exists. Absent while the compaction is still running: there is
  // nothing to show yet, and showing an empty panel would promise one.
  content?: string
  running?: boolean
}

/**
 * The line drawn where a stretch of the conversation was replaced by a summary, with the
 * summary itself behind it. Collapsed by default: the line is what a reader needs while
 * scrolling, and what the model was given is a hover away.
 *
 * While the compaction runs it is the same line with the day's work written on it. The wait is
 * a whole model call and happens before the answer starts, so without the line an impatient
 * reader has a cursor and no reason for it.
 */
export default function CompactionSeam({ content, running }: Props) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const timer = useRef<number | null>(null)

  const cancel = () => {
    if (timer.current !== null) {
      window.clearTimeout(timer.current)
      timer.current = null
    }
  }

  const enter = () => {
    cancel()
    setOpen(true)
  }

  const leave = () => {
    cancel()
    timer.current = window.setTimeout(() => {
      timer.current = null
      setOpen(false)
    }, CLOSE_DELAY)
  }

  useEffect(() => cancel, [])

  const label = (
    <span className="wb-summary-label">
      {running ? <NotePenIcon size={13} /> : null}
      {running ? t('workbench.compacting') : t('workbench.compacted')}
    </span>
  )

  if (running) {
    return (
      <div className="wb-summary" data-running="">
        <p className="wb-summary-head">{label}</p>
      </div>
    )
  }

  return (
    <div
      className="wb-summary"
      role="group"
      aria-label={t('workbench.compacted')}
      data-open={open || undefined}
      tabIndex={0}
      onMouseEnter={enter}
      onMouseLeave={leave}
      onFocus={enter}
      onBlur={leave}
    >
      <p className="wb-summary-head">{label}</p>
      <div className="wb-summary-body">
        <Markdown text={summaryBody(content ?? '')} />
      </div>
    </div>
  )
}

/** What the model was told about a summary, minus the part meant for the model. */
const summaryBody = (content: string) => {
  const split = content.indexOf('\n\n')
  return split === -1 ? content : content.slice(split + 2)
}
