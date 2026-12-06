import type { SVGProps } from 'react'
import {
  ClockIcon,
  ConnectorIcon,
  DashboardIcon,
  DatabaseIcon,
  MemoryIcon,
  NotePenIcon,
  PulseIcon,
  QuestionIcon,
  SchemaIcon,
  ToolIcon,
} from '@console/components/icons'

type Glyph = (props: SVGProps<SVGSVGElement> & { size?: number }) => React.ReactElement

// Icon names a glyph rather than being one — that is the whole reason `Appearance.Icon` is a
// string. This is the only place the two vocabularies meet, so a tool can name a picture without
// knowing what any of them look like, and a page can change the set without touching a tool.
const GLYPHS: Record<string, Glyph> = {
  question: QuestionIcon,
  schema: SchemaIcon,
  memory: MemoryIcon,
  note: NotePenIcon,
  database: DatabaseIcon,
  clock: ClockIcon,
  chart: PulseIcon,
  dashboard: DashboardIcon,
  connector: ConnectorIcon,
  tool: ToolIcon,
}

/** The glyph for a call, and the generic one for a tool that named none. */
export default function ToolGlyph({ name }: { name?: string }) {
  const Glyph = (name && GLYPHS[name]) || ToolIcon
  return (
    <span className="wb-call-glyph">
      <Glyph size={13} />
    </span>
  )
}
