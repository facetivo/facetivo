import { expect, it } from 'vitest'
import { guideArticles, searchGuide } from './guideContent'

const groups = [{ name: 'Data', slugs: ['datasets', 'sql'] }]
const sources = {
  './articles/datasets.en.md': [
    '# Publish a dataset',
    'Choose a **Measure** or a dimension.',
    '## Field usage\n\nReview the source.',
    '```md\n## This belongs to the fenced example\n```',
    '## Grant access\n\nChoose the team.',
  ].join('\n\n'),
  './articles/sql.en.md': '# Run SQL\n\nRun a statement.\n\n## Choose a dataset\n\nSubmit a compliant SQL query.',
  './articles/datasets.zh.md': '# 发布数据集\n\n选择维度。\n\n## 字段用途\n\n检查来源。\n\n## 授权\n\n选择团队。',
}

it('builds localised article indexes with stable section IDs and skips fenced examples', () => {
  const article = guideArticles(sources, 'en', groups)[0].articles[0]
  expect(article.summaryText).toBe('Choose a Measure or a dimension.')
  expect(article.sections.map(({ id, title, line }) => [id, title, line])).toEqual([
    ['section-1', 'Field usage', 1],
    ['section-2', 'Grant access', 9],
  ])
  expect(guideArticles(sources, 'zh', groups)[0].articles[0].sections.map(({ id }) => id))
    .toEqual(['section-1', 'section-2'])
})

it('searches title, category and body together and prioritises title matches within a topic', () => {
  const guide = guideArticles(sources, 'en', groups)
  expect(searchGuide(guide, 'ＤＡＴＡ dataset', 'en')[0].articles.map(({ slug }) => slug)).toEqual(['datasets', 'sql'])
  expect(searchGuide(guide, 'compliant statement', 'en')[0].articles.map(({ slug }) => slug)).toEqual(['sql'])
  expect(searchGuide(guide, 'compliant dimension', 'en')).toEqual([])
})
