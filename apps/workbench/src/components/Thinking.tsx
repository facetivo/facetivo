import { useEffect, useRef, useState } from 'react'
import { useI18n } from '@console/i18n'
import { ChevronDownIcon } from '@console/components/icons'

interface ThinkingProps {
  /** The working-out so far. Empty means the model has not said anything on that channel. */
  text: string
  /** Still arriving: the label ticks and the block is open until the answer starts. */
  active: boolean
  /** Seconds, counted by the caller while `active`. */
  elapsed?: number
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
const Thinking = ({ text, active, elapsed }: ThinkingProps) => {
  const { t } = useI18n()
  const [open, setOpen] = useState(true)
  const touched = useRef(false)

  useEffect(() => {
    // The answer beginning is the moment to get out of the way — once. After that the
    // reader's own choice wins.
    if (active || touched.current) return
    setOpen(false)
  }, [active])

  if (!text.trim()) return null

  const label = active ? t('workbench.reasoningActive') : t('workbench.reasoning')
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
        <ChevronDownIcon size={13} />
      </button>
      {open ? <div className="wb-think-body">{text}</div> : null}
    </div>
  )
}

export default Thinking
