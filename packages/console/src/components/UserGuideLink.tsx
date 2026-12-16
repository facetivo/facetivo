import { BookOpenIcon } from './icons'
import { useIconHint } from './IconHints'

export function UserGuideLink({ href, title }: { href: string; title: string }) {
  const hint = useIconHint(title)
  return <a className="icon-btn" href={href} target="_blank" rel="noopener" aria-label={title} {...hint}>
    <BookOpenIcon size={17} aria-hidden="true" />
  </a>
}
