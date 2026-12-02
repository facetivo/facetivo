import ChartCard from './ChartCard'
import type { ChartSpec } from '../model/spec'

// A fence, drawn: one card on a line of its own, or the cards of a row side by side.
//
// Which of the two is not a layout question here — the fence already said it, by holding one panel
// or several. Nothing guesses from widths: two answers sit on one line because somebody put them
// in the same row, and a row is the only way to say that.
export default function ChartBlock({ spec }: { spec: ChartSpec }) {
  if (spec.panels.length === 1) return <ChartCard panel={spec.panels[0]} />

  return (
    <div className="wb-chart-row">
      {spec.panels.map((panel, at) => (
        // Keyed by position: a row is written as a list, and a panel has no identity beyond
        // where it sits in it.
        <ChartCard key={at} panel={panel} />
      ))}
    </div>
  )
}
