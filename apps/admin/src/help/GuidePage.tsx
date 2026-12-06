import { useParams } from 'react-router-dom'
import { useI18n } from '@console/i18n'
import { UserGuide } from '@console/components/UserGuide'

const articles = import.meta.glob<string>('./articles/*.md', { eager: true, query: '?raw', import: 'default' })

export default function GuidePage() {
  const { t } = useI18n()
  const { topic } = useParams()
  return <div className="user-guide-context"><UserGuide sources={articles} basePath="/help" slug={topic} groups={[
    { name: t('guide.start'), slugs: ['getting-started'] },
    { name: t('guide.access'), slugs: ['users', 'roles-and-groups'] },
    { name: t('guide.models'), slugs: ['providers'] },
    { name: t('guide.data'), slugs: ['datasources', 'native-sql', 'datasets', 'domains-and-access', 'prometheus'] },
    { name: t('guide.platform'), slugs: ['audit-and-usage', 'content-language'] },
  ]} /></div>
}
