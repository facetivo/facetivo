export interface GuideGroup {
  name: string
  slugs: readonly string[]
}

export interface GuideArticle {
  slug: string
  title: string
  summary: string
  summaryText: string
  markdown: string
  sections: { id: string; title: string; line: number }[]
}

export function guideArticles(sources: Record<string, string>, locale: string, groups: readonly GuideGroup[]) {
  return groups.map(({ name, slugs }) => ({
    name,
    articles: slugs.flatMap((slug) => {
      const source = sources[`./articles/${slug}.${locale}.md`]
      if (!source) return []
      const [title = '', summary = '', ...body] = source.trim().split(/\r?\n\r?\n/)
      const markdown = body.join('\n\n')
      const sections: GuideArticle['sections'] = []
      let fence: string | undefined
      for (const [index, line] of markdown.split('\n').entries()) {
        const marker = line.match(/^\s{0,3}(`{3,}|~{3,})(.*)$/)
        if (marker) {
          if (!fence) fence = marker[1]
          else if (marker[1].startsWith(fence) && !marker[2].trim()) fence = undefined
        } else if (!fence && line.startsWith('## ')) {
          sections.push({ id: `section-${sections.length + 1}`, title: line.slice(3).replaceAll('`', ''), line: index + 1 })
        }
      }
      const summaryText = summary.replace(/\*\*([^*]+)\*\*|`([^`]+)`/g, '$1$2')
      return [{ slug, title: title.replace(/^#\s+/, ''), summary, summaryText, markdown, sections }]
    }),
  }))
}

export function searchGuide(groups: ReturnType<typeof guideArticles>, query: string, locale: string) {
  const terms = query.normalize('NFKC').toLocaleLowerCase(locale).trim().split(/\s+/).filter(Boolean)
  if (!terms.length) return groups
  const contains = (source: string, term: string) => source.normalize('NFKC').toLocaleLowerCase(locale).includes(term)
  return groups.flatMap((group) => {
    const articles = group.articles.filter((article) => terms.every((term) =>
      [article.title, article.summaryText, article.markdown, group.name].some((source) => contains(source, term))))
    articles.sort((left, right) =>
      terms.filter((term) => contains(right.title, term)).length - terms.filter((term) => contains(left.title, term)).length)
    return articles.length ? [{ name: group.name, articles }] : []
  })
}
