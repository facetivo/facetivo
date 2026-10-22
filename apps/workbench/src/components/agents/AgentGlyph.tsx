import type { ReactElement, SVGProps } from 'react'
import {
  CompassIcon,
  DatabaseIcon,
  MemoryIcon,
  NotePenIcon,
  RobotIcon,
  SchemaIcon,
  SearchIcon,
  SparklesIcon,
  ToolIcon,
} from '@console/components/icons'

type Glyph = (props: SVGProps<SVGSVGElement> & { size?: number }) => ReactElement

// An agent's icon is a name, not a picture. This is the one place the name meets a drawing, so an
// agent saved with `sparkles` keeps meaning the same thing when the set of drawings changes.
const GLYPHS: Record<string, Glyph> = {
  robot: RobotIcon,
  sparkles: SparklesIcon,
  memory: MemoryIcon,
  notes: NotePenIcon,
  database: DatabaseIcon,
  schema: SchemaIcon,
  search: SearchIcon,
  compass: CompassIcon,
  tool: ToolIcon,
}

/** The palette the editor offers. The first one is what an agent that named none is drawn with. */
export const AGENT_ICONS = [
  'robot',
  'sparkles',
  'memory',
  'notes',
  'database',
  'schema',
  'search',
  'compass',
] as const

export default function AgentGlyph({ icon, size = 18 }: { icon?: string; size?: number }) {
  const Glyph = (icon && GLYPHS[icon]) || RobotIcon
  return <Glyph size={size} />
}
