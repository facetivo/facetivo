import { useEffect, useRef, useState } from 'react'
import { useI18n } from '@console/i18n'
import { ChevronRightIcon } from '@console/components/icons'

interface ThinkingProps {
  /** The working-out so far. Empty means the model has not said anything on that channel. */
  text: string
  /** Still arriving: the label ticks and the block is open until the answer starts. */
  active: boolean
  /** Seconds, counted by the caller while `active`. */
  elapsed?: number
  /** Nothing has arrived for long enough that waiting quietly would be a lie. */
  stalled?: boolean
}

// A thinking model works before it answers, and that work is worth showing rather than
// hiding behind a spinner: the reader can see what it is weighing, and can leave it open or
// shut it.
//
// Three states, and the middle one is the one that matters:
//   - thinking, no answer yet → open, so the work is readable as it arrives;
//   - answer started → shut, because from here on the answer is the point, not the notes;
//   - finished with reasoning kept → shut, and reopening reads the notes back.
//
// The shut/open choice is the reader's after the first answer text, so their toggle is not
// overruled by the next delta.
const Thinking = ({ text, active, elapsed, stalled }: ThinkingProps) => {
  const { t } = useI18n()
  const [open, setOpen] = useState(true)
  const touched = useRef(false)
  const body = useRef<HTMLDivElement>(null)

  useEffect(() => {
    // It follows the answer, not the clock: open while the work is still arriving, shut the
    // moment the answer starts — and once the reader has chosen, their choice stands. A block
    // that is decided at mount and never revisited would stay shut through the whole wait, since
    // the first frame of a reply has no working-out in it yet.
    if (touched.current) return
    setOpen(active)
  }, [active])

  useEffect(() => {
    // The block is capped and scrolls inside itself, so the transcript cannot carry the reader
    // along: while the work is arriving, the newest line is the one being written, and it has to
    // be the one on screen. Once it has stopped it is history, and the block stays where it was.
    const node = body.current
    if (!node || !active) return
    node.scrollTop = node.scrollHeight
  }, [text, active])

  if (!text.trim()) return null

  const label = stalled
    ? t('workbench.reasoningStalled')
    : active
      ? t('workbench.reasoningActive')
      : t('workbench.reasoning')
  return (
    <div className="wb-think" data-open={open || undefined}>
      <button
        type="button"
        className="wb-think-head"
        aria-expanded={open}
        onClick={() => {
          touched.current = true
          setOpen((value) => !value)
        }}
      >
        <span className="wb-think-dot" aria-hidden="true" />
        <span className="wb-think-label" key={label}>
          {label}
        </span>
        {active && elapsed ? (
          <span className="wb-think-elapsed">{elapsed}s</span>
        ) : null}
        <ChevronRightIcon size={13} />
      </button>
      {open ? (
        <div className="wb-think-body" ref={body}>
          {text}
        </div>
      ) : null}
    </div>
  )
}

export default Thinking
