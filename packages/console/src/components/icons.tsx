import type { SVGProps } from 'react'

type IconProps = SVGProps<SVGSVGElement> & { size?: number }

function Svg({ size = 16, children, ...rest }: IconProps) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.7}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      {...rest}
    >
      {children}
    </svg>
  )
}

export const SaveIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M5 3h11l5 5v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2Z" />
    <path d="M7 3v6h9V3M7 21v-8h10v8" />
  </Svg>
)

export const UndoIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="m9 5-5 5 5 5M4 10h10a6 6 0 0 1 6 6v2" />
  </Svg>
)

export const RedoIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="m15 5 5 5-5 5m5-5H10a6 6 0 0 0-6 6v2" />
  </Svg>
)

export const InfoIcon = (props: IconProps) => (
  <Svg {...props}>
    <circle cx="12" cy="12" r="9" />
    <path d="M12 11v5m0-8h.01" />
  </Svg>
)

export const StarIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="m12 2.8 2.8 5.7 6.3.9-4.6 4.4 1.1 6.3-5.6-3-5.6 3 1.1-6.3-4.6-4.4 6.3-.9z" />
  </Svg>
)

export const FolderPlusIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M12 19H4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h5l3 3h8a2 2 0 0 1 2 2v3" />
    <path d="M18 14v8m-4-4h8" />
  </Svg>
)

export const TablePlusIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M12 20H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v6M3 9h18M9 9v11" />
    <path d="M18 14v8m-4-4h8" />
  </Svg>
)

export const FolderIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M3 7.5A1.5 1.5 0 0 1 4.5 6h3.6a1.5 1.5 0 0 1 1.2.6l1 1.4h8.2A1.5 1.5 0 0 1 20 9.5v8A1.5 1.5 0 0 1 18.5 19h-14A1.5 1.5 0 0 1 3 17.5z" />
  </Svg>
)

export const OverviewIcon = (props: IconProps) => (
  <Svg {...props}>
    <rect x="3" y="3" width="7" height="7" rx="1.5" />
    <rect x="14" y="3" width="7" height="7" rx="1.5" />
    <rect x="3" y="14" width="7" height="7" rx="1.5" />
    <rect x="14" y="14" width="7" height="7" rx="1.5" />
  </Svg>
)

export const PencilIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M4 20h4l10-10a2.1 2.1 0 0 0-3-3L5 17v3Z" />
    <path d="M13.5 6.5 17.5 10.5" />
  </Svg>
)

export const DashboardIcon = (props: IconProps) => (
  <Svg {...props}>
    <rect x="3" y="4" width="18" height="16" rx="2.5" />
    <path d="M7 16v-4" />
    <path d="M11 16v-7" />
    <path d="M15 16v-2.5" />
  </Svg>
)

export const UsersIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M16 19v-1.5a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4V19" />
    <circle cx="9" cy="7" r="3.2" />
    <path d="M18 19v-1.2a3.6 3.6 0 0 0-2.6-3.4" />
    <path d="M15.4 4.2a3.2 3.2 0 0 1 0 6" />
  </Svg>
)

/** One person: a personal space, as opposed to the two people a group space draws. */
export const UserIcon = (props: IconProps) => (
  <Svg {...props}>
    <circle cx="12" cy="8.2" r="3.6" />
    <path d="M5.6 19.4c0-3.4 2.9-5.6 6.4-5.6s6.4 2.2 6.4 5.6" />
  </Svg>
)

export const UserPlusIcon = (props: IconProps) => (
  <Svg {...props}>
    <circle cx="9" cy="7" r="3.2" />
    <path d="M2.5 19v-1.5a4 4 0 0 1 4-4h5a4 4 0 0 1 4 4V19M19 8v7m-3.5-3.5h7" />
  </Svg>
)

export const AccessIcon = (props: IconProps) => (
  <Svg {...props}>
    <circle cx="8.6" cy="12" r="3.4" />
    <path d="M12 12h9" />
    <path d="M18 12v3" />
    <path d="M15.2 12v2.2" />
  </Svg>
)

export const WorkbenchIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M6 4h12a3 3 0 0 1 3 3v7a3 3 0 0 1-3 3H9l-6 4V7a3 3 0 0 1 3-3Z" />
    <path d="M7.5 9h9m-9 4H13" />
  </Svg>
)

export const ProviderIcon = (props: IconProps) => (
  <Svg {...props}>
    <rect x="3" y="3" width="7" height="6" rx="1.5" />
    <rect x="14" y="15" width="7" height="6" rx="1.5" />
    <rect x="3" y="15" width="7" height="6" rx="1.5" />
    <path d="M10 6h4a3 3 0 0 1 3 3v6" />
    <path d="M10 18h4" />
  </Svg>
)

export const RolesIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M12 3l7 3v5.2c0 4.3-2.9 7.6-7 9.8-4.1-2.2-7-5.5-7-9.8V6l7-3z" />
    <path d="M9.4 12.1l1.8 1.8 3.5-3.6" />
  </Svg>
)

export const GroupsIcon = (props: IconProps) => (
  <Svg {...props}>
    <rect x="3.5" y="4.5" width="17" height="15" rx="2.6" />
    <circle cx="9.3" cy="10.6" r="2" />
    <path d="M6 15.9c.5-1.3 1.7-2.1 3.3-2.1s2.8.8 3.3 2.1" />
    <path d="M15 9.4h3.1M15 12.4h3.1M15 15.4h3.1" />
  </Svg>
)

export const MenuIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M3.5 6.5h13M3.5 11h13M3.5 15.5h13" />
  </Svg>
)

export const SearchIcon = (props: IconProps) => (
  <Svg {...props}>
    <circle cx="10.5" cy="10.5" r="6.5" />
    <path d="M15.5 15.5L20 20" />
  </Svg>
)

export const PlusIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M12 5v14M5 12h14" />
  </Svg>
)

export const SortDirectionIcon = ({ descending, ...props }: IconProps & { descending: boolean }) => (
  <Svg {...props}>
    <path d={descending ? 'M5 4v16M2 17l3 3 3-3' : 'M5 20V4M2 7l3-3 3 3'} />
    <path d={descending ? 'M11 6h10M11 12h7M11 18h4' : 'M11 6h4M11 12h7M11 18h10'} />
  </Svg>
)

export const ChevronDownIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M6 9.5l6 6 6-6" />
  </Svg>
)

export const ChevronUpIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M6 14.5l6-6 6 6" />
  </Svg>
)

export const ChevronLeftIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M14.5 6l-6 6 6 6" />
  </Svg>
)

export const ChevronRightIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M9.5 6l6 6-6 6" />
  </Svg>
)

export const ArrowLeftIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M19 12H5M11 6l-6 6 6 6" />
  </Svg>
)

export const ArrowRightIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M5 12h14M13 6l6 6-6 6" />
  </Svg>
)

export const SunIcon = (props: IconProps) => (
  <Svg {...props}>
    <circle cx="12" cy="12" r="4" />
    <path d="M12 2.5v2M12 19.5v2M2.5 12h2M19.5 12h2M5.2 5.2l1.4 1.4M17.4 17.4l1.4 1.4M18.8 5.2l-1.4 1.4M6.6 17.4l-1.4 1.4" />
  </Svg>
)

export const MoonIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M20 14.5A8 8 0 0 1 9.5 4 8.2 8.2 0 1 0 20 14.5z" />
  </Svg>
)

export const LogOutIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M14 4h4.5A1.5 1.5 0 0 1 20 5.5v13a1.5 1.5 0 0 1-1.5 1.5H14" />
    <path d="M10 8l-4 4 4 4M6 12h10" />
  </Svg>
)

export const MoreIcon = (props: IconProps) => (
  <Svg {...props}>
    <circle cx="5.5" cy="12" r="1.3" fill="currentColor" stroke="none" />
    <circle cx="12" cy="12" r="1.3" fill="currentColor" stroke="none" />
    <circle cx="18.5" cy="12" r="1.3" fill="currentColor" stroke="none" />
  </Svg>
)

export const UploadIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M12 15.5V4" />
    <path d="M8 7.5l4-3.5 4 3.5" />
    <path d="M4.5 14.5v3.2A1.8 1.8 0 0 0 6.3 19.5h11.4a1.8 1.8 0 0 0 1.8-1.8v-3.2" />
  </Svg>
)

export const CloseIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M6 6l12 12M18 6L6 18" />
  </Svg>
)

export const TrashIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M4 7h16M9.5 7V5.2A1.2 1.2 0 0 1 10.7 4h2.6a1.2 1.2 0 0 1 1.2 1.2V7" />
    <path d="M6.5 7l.8 12.1A1.4 1.4 0 0 0 8.7 20.5h6.6a1.4 1.4 0 0 0 1.4-1.4L17.5 7" />
  </Svg>
)

export const KeyIcon = (props: IconProps) => (
  <Svg {...props}>
    <circle cx="8" cy="8" r="3.6" />
    <path d="M10.6 10.6L20 20M16.4 16.4l2-2M13.6 13.6l2-2" />
  </Svg>
)

export const ArrowUpRightIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M7 17L17 7M9 7h8v8" />
  </Svg>
)

export const AlertIcon = (props: IconProps) => (
  <Svg {...props}>
    <circle cx="12" cy="12" r="9" />
    <path d="M12 7.5v5.5M12 16.2v.3" />
  </Svg>
)

export const TableIcon = (props: IconProps) => (
  <Svg {...props}>
    <rect x="3" y="4" width="18" height="16" rx="2" />
    <path d="M3 9h18M3 14.5h18M10 9v11" />
  </Svg>
)

export const CalendarIcon = (props: IconProps) => (
  <Svg {...props}>
    <rect x="3" y="5" width="18" height="16" rx="2" />
    <path d="M7 3v4M17 3v4M3 10h18" />
  </Svg>
)

export const CheckIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M5 12.5l4.5 4.5L19 7" />
  </Svg>
)

export const BrandMark = (props: IconProps) => (
  <Svg viewBox="0 0 32 32" stroke="none" {...props}>
    <rect width="32" height="32" rx="8" fill="#3256ac" />
    <path d="M8 11l3-4h14l-3 4zM8 14h14l-3 4H8z" fill="#fff" />
    <path d="M8 21h6v1l-6 4z" fill="#a4bfff" />
  </Svg>
)

export const RefreshIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M20 11.5a8 8 0 0 0-13.7-4.7L4 9" />
    <path d="M4 4.5V9h4.5" />
    <path d="M4 12.5a8 8 0 0 0 13.7 4.7L20 15" />
    <path d="M20 19.5V15h-4.5" />
  </Svg>
)

export const PanelRightIcon = (props: IconProps) => (
  <Svg {...props}>
    <rect x="3" y="3" width="18" height="18" rx="2" />
    <path d="M15 3v18" />
  </Svg>
)

/** The same frame, with the column on the other side: the switch that opens a page's list. */
export const PanelLeftIcon = (props: IconProps) => (
  <Svg {...props}>
    <rect x="3" y="3" width="18" height="18" rx="2" />
    <path d="M9 3v18" />
  </Svg>
)

export const MaximizeIcon = (props: IconProps) => (
  <Svg {...props}>
    <polyline points="15 3 21 3 21 9" />
    <polyline points="9 21 3 21 3 15" />
    <line x1="21" y1="3" x2="14" y2="10" />
    <line x1="3" y1="21" x2="10" y2="14" />
  </Svg>
)

export const SendIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M22 2 11 13" />
    <path d="M22 2l-7 20-4-9-9-4Z" />
  </Svg>
)

export const StopIcon = (props: IconProps) => (
  <Svg stroke="none" {...props}>
    <rect x="6" y="6" width="12" height="12" rx="2" fill="currentColor" />
  </Svg>
)

// A statement somebody is about to run: an outline, not a filled triangle, because it sits beside
// other outline actions rather than standing on its own.
export const PlayIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M8 5.5v13l10.5-6.5z" />
  </Svg>
)

export const DownloadIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M12 3v11" />
    <path d="m7.5 10 4.5 4.5L16.5 10" />
    <path d="M4 17.5v1A2.5 2.5 0 0 0 6.5 21h11A2.5 2.5 0 0 0 20 18.5v-1" />
  </Svg>
)

export const CopyIcon = (props: IconProps) => (
  <Svg {...props}>
    <rect x="9" y="9" width="12" height="12" rx="2" />
    <path d="M5 15V5a2 2 0 0 1 2-2h10" />
  </Svg>
)

export const ThumbUpIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M7 21V10l4.5-8a2 2 0 0 1 3.5 1.7L14 10h5.3a2 2 0 0 1 2 2.4l-1.6 7A2 2 0 0 1 17.7 21H7Z" />
    <path d="M7 10H3v11h4" />
  </Svg>
)

export const ThumbDownIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M17 3v11l-4.5 8a2 2 0 0 1-3.5-1.7L10 14H4.7a2 2 0 0 1-2-2.4l1.6-7A2 2 0 0 1 6.3 3H17Z" />
    <path d="M17 14h4V3h-4" />
  </Svg>
)

export const DatabaseIcon = (props: IconProps) => (
  <Svg {...props}>
    <ellipse cx="12" cy="5" rx="9" ry="3" />
    <path d="M3 5v14a9 3 0 0 0 18 0V5" />
    <path d="M3 12a9 3 0 0 0 18 0" />
  </Svg>
)

// A page anybody here may open: visible, not shared — nothing is handed out, the slug was already
// the address.
export const EyeIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M2 12s3.6-6.4 10-6.4S22 12 22 12s-3.6 6.4-10 6.4S2 12 2 12z" />
    <circle cx="12" cy="12" r="2.8" />
  </Svg>
)

export const EyeOffIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M4.6 7.2C2.9 8.7 2 12 2 12s3.6 6.4 10 6.4c1.6 0 3-.4 4.2-1" />
    <path d="M9.9 5.7A11 11 0 0 1 12 5.6c6.4 0 10 6.4 10 6.4s-1 1.8-2.9 3.5" />
    <path d="M3 3l18 18" />
  </Svg>
)

export const GlobeIcon = (props: IconProps) => (
  <Svg {...props}>
    <circle cx="12" cy="12" r="9" />
    <path d="M3 12h18" />
    <path d="M12 3c2.4 2.4 3.6 5.4 3.6 9s-1.2 6.6-3.6 9c-2.4-2.4-3.6-5.4-3.6-9S9.6 5.4 12 3z" />
  </Svg>
)

export const BookOpenIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M12 7a4 4 0 0 0-4-4H3v16h5a4 4 0 0 1 4 2 4 4 0 0 1 4-2h5V3h-5a4 4 0 0 0-4 4z" />
    <path d="M12 7v14" />
  </Svg>
)

export const DocumentIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M6.5 2.5H14L19.5 8v11.5a2 2 0 0 1-2 2h-11a2 2 0 0 1-2-2v-15a2 2 0 0 1 2-2Z" />
    <path d="M14 3v4a1 1 0 0 0 1 1h4M8.5 12h7m-7 4h5" />
  </Svg>
)

export const QueryLogIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M4 5h16M4 11h6m-6 6h5" />
    <circle cx="16" cy="14.5" r="4" />
    <path d="m19 17.5 3 3" />
  </Svg>
)

export const WrenchIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M20.6 6.5a6 6 0 0 1-7.5 7.9L7 20.5a2.5 2.5 0 0 1-3.5-3.6l6.1-6.1a6 6 0 0 1 7.9-7.5l-4 4 3.1 3.2Z" />
  </Svg>
)

export const WorkflowIcon = (props: IconProps) => (
  <Svg {...props}>
    <rect x="3" y="3" width="6.5" height="6.5" rx="1.75" />
    <rect x="14.5" y="14.5" width="6.5" height="6.5" rx="1.75" />
    <path d="M6.25 9.5v5.25a3 3 0 0 0 3 3h5.25m-2-11.5h5.25v5.25m-2.5-2.25 2.5 2.5 2.5-2.5" />
  </Svg>
)

export const NotePenIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M16 12V6a2 2 0 0 0-2-2H7a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h5" />
    <path d="M8.5 8h5" />
    <path d="M8.5 12h3" />
    <path d="M17.5 21.4 18 19l4.4-4.4a1.6 1.6 0 0 0-2.3-2.3L15.7 16.7l-.5 2.4z" />
  </Svg>
)

// Angle brackets: a page whose body is markup rather than prose. The pair is what makes it a
// different kind of page in a tree, so it is the smallest thing that says "tag" on its own.
export const CodeIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M9 8.5 5.5 12 9 15.5" />
    <path d="m15 8.5 3.5 3.5-3.5 3.5" />
  </Svg>
)

// A question mark in a speech bubble: the glyph a tool that stops to ask names for itself.
export const QuestionIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M20.5 12.2a7.5 7.5 0 0 1-10.8 6.7L4 20.2l1.4-5.1A7.5 7.5 0 1 1 20.5 12.2z" />
    <path d="M9.9 9.4a2.2 2.2 0 1 1 2.8 2.4c-.5.2-.8.7-.8 1.2v.4" />
    <path d="M12 16.6h.01" />
  </Svg>
)

// Braces: reading a contract is looking something up in a shape. Nothing between them — at the
// size a row draws this, two more strokes read as a face rather than as a schema.
export const SchemaIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M9 4.5c-2 0-2.6.9-2.6 2.6v2.3c0 1.3-.7 2.1-2.1 2.6 1.4.5 2.1 1.3 2.1 2.6v2.3c0 1.7.6 2.6 2.6 2.6" />
    <path d="M15 4.5c2 0 2.6.9 2.6 2.6v2.3c0 1.3.7 2.1 2.1 2.6-1.4.5-2.1 1.3-2.1 2.6v2.3c0 1.7-.6 2.6-2.6 2.6" />
  </Svg>
)

// A bookmarked page: something kept for later, which is what a memory is.
export const MemoryIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M6.5 3.5h11a1 1 0 0 1 1 1v16l-6.5-3.6-6.5 3.6v-16a1 1 0 0 1 1-1z" />
  </Svg>
)

// What a tool that says nothing about itself is drawn with: a call was made, and that is all the
// page knows.
export const ToolIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M14.7 6.3a4 4 0 0 1 5.4 5.2l-8.5 8.5a2.4 2.4 0 0 1-3.4-3.4l8.5-8.5a4 4 0 0 1-2-1.8z" />
    <path d="M6.6 4.5 4.5 6.6l2.6 2.6 2.1-2.1z" />
  </Svg>
)

// A share: the envelope leaving its box, which is what happens to the text.
export const ShareIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M12 3v12" />
    <path d="M8 7l4-4 4 4" />
    <path d="M5 14v5a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2v-5" />
  </Svg>
)

export const SettingsIcon = (props: IconProps) => (
  <Svg {...props}>
    <circle cx="12" cy="12" r="3" />
    <path d="M19.4 15a1.7 1.7 0 0 0 .3 1.9l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.9-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1A1.7 1.7 0 0 0 9 19.4l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.9 1.7 1.7 0 0 0-1.5-1H5a2 2 0 1 1 0-4h.1A1.7 1.7 0 0 0 6.6 9a1.7 1.7 0 0 0-.3-1.9l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.9.3H11a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.9-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.9V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z" />
  </Svg>
)


export const MinimizeIcon = (props: IconProps) => (
  <Svg {...props}>
    <polyline points="4 14 10 14 10 20" />
    <polyline points="20 10 14 10 14 4" />
    <line x1="14" y1="10" x2="21" y2="3" />
    <line x1="3" y1="21" x2="10" y2="14" />
  </Svg>
)

// An agent is a saved way of working rather than a person, so it is drawn as the thing that
// works: a small machine with a face. The name is a glyph, not the glyph itself.
export const RobotIcon = (props: IconProps) => (
  <Svg {...props}>
    <rect x="4" y="7" width="16" height="12" rx="3" />
    <path d="M12 3v4" />
    <circle cx="12" cy="3" r="1" />
    <circle cx="9.2" cy="13" r="1.1" fill="currentColor" stroke="none" />
    <circle cx="14.8" cy="13" r="1.1" fill="currentColor" stroke="none" />
    <path d="M9 17h6" />
  </Svg>
)

export const ConnectorIcon = (props: IconProps) => (
  <Svg {...props}>
    <circle cx="5" cy="6" r="2" />
    <circle cx="19" cy="6" r="2" />
    <circle cx="12" cy="18" r="2" />
    <path d="M6.8 7.2 10.8 16M17.2 7.2 13.2 16M7 6h10" />
  </Svg>
)

export const WeComIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M4 6.5A3.5 3.5 0 0 1 7.5 3h7A3.5 3.5 0 0 1 18 6.5v4a3.5 3.5 0 0 1-3.5 3.5H9l-3.5 3v-3A3.5 3.5 0 0 1 4 10.5z" />
    <path d="M11 17h4l3.5 3v-3A2.5 2.5 0 0 0 21 14.5V11a2.5 2.5 0 0 0-1-2" />
    <path d="M8 8.5h6" />
  </Svg>
)

export const WebhookIcon = (props: IconProps) => (
  <Svg {...props}>
    <circle cx="5" cy="6" r="2" />
    <circle cx="19" cy="12" r="2" />
    <circle cx="5" cy="18" r="2" />
    <path d="M7 6h5a4 4 0 0 1 4 4M7 18h5a4 4 0 0 0 4-4" />
  </Svg>
)

// The glyph an agent gets when it named none, and one of the palette's choices: a way of working
// that is more than a prompt.
export const SparklesIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M12 3.5 13.6 9 19 10.6 13.6 12.2 12 17.7 10.4 12.2 5 10.6 10.4 9z" />
    <path d="M18.5 16.2l.7 2.1 2.1.7-2.1.7-.7 2.1-.7-2.1-2.1-.7 2.1-.7z" />
  </Svg>
)

// A way of reading an agent list or a tool group when a heading is wanted but no picture is.
export const CompassIcon = (props: IconProps) => (
  <Svg {...props}>
    <circle cx="12" cy="12" r="8.5" />
    <path d="m15.4 8.6-2.1 4.7-4.7 2.1 2.1-4.7z" />
  </Svg>
)

// The context tool asks the clock, so its card and its call are drawn as one.
export const ClockIcon = (props: IconProps) => (
  <Svg {...props}>
    <circle cx="12" cy="12" r="8.5" />
    <path d="M12 7.5V12l3 1.8" />
  </Svg>
)

// A funnel: the column's filter, and nothing else.
export const FunnelIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M4 5h16l-6 7v6l-4 2v-8z" />
  </Svg>
)

export const ClearFiltersIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M17 8.5 20 5H4l6 7v8l4-2v-6" />
    <path d="m16.5 12.5 5 5m0-5-5 5" />
  </Svg>
)

// A reading that goes up and down: behaviour, rather than the platform's own state.
export const PulseIcon = (props: IconProps) => (
  <Svg {...props}>
    <path d="M3 13.5h3.2l2.3-6 3.4 10 2.4-6.5H21" />
    <path d="M3 20h18" />
  </Svg>
)
