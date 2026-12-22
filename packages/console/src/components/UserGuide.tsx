import { useEffect, useId, useMemo, useRef, useState, type CSSProperties } from 'react'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { Link, useLocation } from 'react-router-dom'
import { useI18n } from '../i18n'
import { ArrowLeftIcon, ChevronRightIcon, SearchIcon } from './icons'
import { guideArticles, searchGuide, type GuideGroup } from './guideContent'
import { PanelResize, type usePanelResize } from './PanelResize'
import { Input } from './ui'
import './user-guide.css'

interface UserGuideProps {
  sources: Record<string, string>
  groups: readonly GuideGroup[]
  basePath: string
  slug?: string
  sidebarResize?: ReturnType<typeof usePanelResize>
}

export function UserGuide({ sources, groups, basePath, slug, sidebarResize }: UserGuideProps) {
  const { locale, t } = useI18n()
  const { hash } = useLocation()
  const root = useRef<HTMLDivElement>(null)
  const sidebarId = useId()
  const [query, setQuery] = useState('')
  const topics = useMemo(() => guideArticles(sources, locale, groups), [sources, locale, groups])
  const results = useMemo(() => searchGuide(topics, query, locale), [topics, query, locale])
  const currentGroup = topics.find((group) => group.articles.some((article) => article.slug === slug))
  const current = currentGroup?.articles.find((article) => article.slug === slug)
  const articlePath = (name: string) => `${basePath}/${name}`

  useEffect(() => {
    const section = /^#section-\d+$/.test(hash) ? document.getElementById(hash.slice(1)) : undefined
    if (section) {
      section.scrollIntoView({ block: 'start' })
      return
    }
    root.current?.scrollIntoView({ block: 'start' })
    if (slug) root.current?.querySelector<HTMLElement>('h2[tabindex="-1"]')?.focus({ preventScroll: true })
  }, [slug, hash, locale])

  const search = <div className="user-guide-search" role="search">
    <SearchIcon size={16} aria-hidden="true" />
    <Input type="search" aria-label={t('guide.search')} placeholder={t('guide.search')} value={query}
      onChange={(event) => setQuery(event.target.value)} />
  </div>

  const noMatches = <p className="user-guide-empty" role="status">{t('guide.noMatches')}</p>

  return <div className="user-guide" ref={root} data-article={Boolean(slug)}
    style={slug && sidebarResize ? { '--guide-width': `${sidebarResize.width}px` } as CSSProperties : undefined}>
    {!slug ? <div className="user-guide-home">
      {search}
      {results.length ? <nav className="user-guide-topics" aria-label={t('guide.topics')}>
        {results.map((group) => <section className="user-guide-topic" key={group.name}>
          <h2>{group.name}</h2>
          <ul>
            {group.articles.map((article) => <li key={article.slug}>
              <Link to={articlePath(article.slug)}>
                <span className="user-guide-topic-title">{article.title}</span>
                <ChevronRightIcon size={16} aria-hidden="true" />
              </Link>
            </li>)}
          </ul>
        </section>)}
      </nav> : noMatches}
    </div> : <>
      <aside id={sidebarId} className="user-guide-sidebar">
        <Link className="user-guide-back" to={basePath}><ArrowLeftIcon size={16} aria-hidden="true" />{t('guide.allTopics')}</Link>
        {search}
        {results.length ? <nav aria-label={t('guide.topics')}>
          {results.map((group) => <div className="user-guide-nav-group" key={group.name}>
            <p>{group.name}</p>
            <ul>
              {group.articles.map((article) => <li key={article.slug}>
                <Link to={articlePath(article.slug)} aria-current={article.slug === slug ? 'page' : undefined}>{article.title}</Link>
              </li>)}
            </ul>
          </div>)}
        </nav> : noMatches}
      </aside>
      {sidebarResize ? <PanelResize resize={sidebarResize} controls={sidebarId}
        label={t('workbench.layout.resizePanel', { name: t('guide.topics') })} /> : null}
      <article className="user-guide-article">
        <Link className="user-guide-back user-guide-compact-back" to={basePath}>
          <ArrowLeftIcon size={16} aria-hidden="true" />{t('guide.allTopics')}
        </Link>
        {current ? <>
          <h2 className="user-guide-article-title" tabIndex={-1}>{current.title}</h2>
          <div className="user-guide-intro"><ReactMarkdown skipHtml>{current.summary}</ReactMarkdown></div>
          {current.sections.length > 1 ? <details className="user-guide-outline">
            <summary>{t('guide.contents')}</summary>
            <ul>
              {current.sections.map((section) => <li key={section.id}><a href={`#${section.id}`}>{section.title}</a></li>)}
            </ul>
          </details> : null}
          <div className="user-guide-body">
            <ReactMarkdown skipHtml remarkPlugins={[remarkGfm]} components={{
              h2: ({ node, children }) => <h3 id={current.sections.find((section) => section.line === node?.position?.start.line)?.id} tabIndex={-1}>{children}</h3>,
              h3: ({ children }) => <h4>{children}</h4>,
              table: ({ children }) => <div className="user-guide-table"><table>{children}</table></div>,
              a: ({ href, children }) => href && /^\.\/[a-z\d-]+(?:#[a-z\d-]+)?$/.test(href)
                ? <Link to={articlePath(href.slice(2))}>{children}</Link>
                : <a href={href}>{children}</a>,
            }}>{current.markdown}</ReactMarkdown>
          </div>
          {currentGroup && currentGroup.articles.length > 1 ? <nav className="user-guide-related" aria-label={t('guide.related')}>
            <h3>{t('guide.related')}</h3>
            <ul>
              {currentGroup.articles.filter((article) => article.slug !== current.slug).map((article) =>
                <li key={article.slug}><Link to={articlePath(article.slug)}>{article.title}</Link></li>)}
            </ul>
          </nav> : null}
        </> : <h2 className="user-guide-article-title" tabIndex={-1}>{t('guide.notFound')}</h2>}
      </article>
    </>}
  </div>
}
