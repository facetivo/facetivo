import type { ReactNode, SVGProps } from 'react'
import type { ChartKind } from '../model/spec'

// The drawing a kind makes, at the size of a button. A menu of sixteen words makes a reader
// translate each one into a shape before choosing; the shape is the label, and the requirement each
// kind has rides along in the button's title.

type IconProps = SVGProps<SVGSVGElement> & { size?: number }

function Svg({ size = 16, children, ...rest }: IconProps) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.5}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      {...rest}
    >
      {children}
    </svg>
  )
}

const shapes: Record<ChartKind, ReactNode> = {
  table: (
    <>
      <rect x="3" y="5" width="18" height="14" rx="1.5" />
      <path d="M3 10h18M9 10v9M15 10v9" />
    </>
  ),
  number: (
    <>
      <path d="M8 8l3-2v12" />
      <path d="M14 18h4" />
    </>
  ),
  line: <path d="M3 17l5-6 4 3 5-7 4 4" />,
  bar: (
    <>
      <path d="M4 20V11M10 20V6M16 20v-6M22 20V9" />
    </>
  ),
  area: (
    <>
      <path d="M3 16l5-6 4 3 5-6 4 3v10H3z" />
      <path d="M3 16l5-6 4 3 5-6 4 3" />
    </>
  ),
  pie: (
    <>
      <circle cx="12" cy="12" r="8" />
      <path d="M12 4v8h8" />
    </>
  ),
  funnel: <path d="M3 5h18l-6 7v6l-6 3v-9z" />,
  sunburst: (
    <>
      <circle cx="12" cy="12" r="8" />
      <circle cx="12" cy="12" r="4" />
      <path d="M12 4v4M12 16v4M4 12h4M16 12h4" />
    </>
  ),
  radar: <path d="M12 4l7 5-2.5 8h-9L5 9z" />,
  heatmap: (
    <>
      <rect x="3" y="4" width="6" height="6" rx="1" />
      <rect x="15" y="4" width="6" height="6" rx="1" />
      <rect x="9" y="14" width="6" height="6" rx="1" />
    </>
  ),
  pivot: (
    <>
      <rect x="3" y="4" width="18" height="16" rx="1.5" />
      <path d="M3 9h18M12 9v11" />
    </>
  ),
  waterfall: <path d="M3 9h4V5h4v9h4V8h4v8h2" />,
  sankey: (
    <>
      <path d="M4 6h4v6h4v6h8" />
      <path d="M4 18h4v-4" />
      <path d="M8 6h12" />
    </>
  ),
  boxplot: (
    <>
      <rect x="7" y="8" width="10" height="8" rx="1" />
      <path d="M12 4v4M12 16v4M4 12h3M17 12h3" />
    </>
  ),
  gauge: (
    <>
      <path d="M4 17a8 8 0 0116 0" />
      <path d="M12 17l4-5" />
    </>
  ),
  scatter: (
    <>
      <circle cx="7" cy="15" r="1.4" />
      <circle cx="11" cy="9" r="1.4" />
      <circle cx="15" cy="13" r="1.4" />
      <circle cx="17" cy="6" r="1.4" />
    </>
  ),
  // Bars that touch: a range cut into pieces, not a row of categories.
  histogram: (
    <>
      <path d="M3 20h18" />
      <path d="M4 20v-5h4v5M8 20V9h4v11M12 20v-8h4v8M16 20v-3h4v3" />
    </>
  ),
  // Bars either side of a centre line.
  divergingBar: (
    <>
      <path d="M12 4v16" />
      <path d="M12 6h6M12 10H6M12 14h4M12 18H8" />
    </>
  ),
  // A sheet of words: a text panel asks nothing.
  text: (
    <>
      <rect x="4" y="4" width="16" height="16" rx="1.5" />
      <path d="M8 9h8M8 13h8M8 17h5" />
    </>
  ),
}

export function KindIcon({ kind, size = 15 }: { kind: ChartKind; size?: number }) {
  return <Svg size={size}>{shapes[kind]}</Svg>
}
