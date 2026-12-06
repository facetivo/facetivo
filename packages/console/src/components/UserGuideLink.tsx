import { BookOpenIcon } from './icons'

export function UserGuideLink({ href, title }: { href: string; title: string }) {
  return <a className="icon-btn" href={href} target="_blank" rel="noopener" aria-label={title} title={title}>
    <BookOpenIcon size={17} aria-hidden="true" />
  </a>
}
