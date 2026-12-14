import { useParams } from 'react-router-dom'
import { useI18n } from '@console/i18n'
import { UserGuide } from '@console/components/UserGuide'
import { PageHead } from '../pages/shell/Pane'
import { useSpace } from '../state/space'

const articles = import.meta.glob<string>('./articles/*.md', { eager: true, query: '?raw', import: 'default' })

export default function GuidePage() {
  const { t } = useI18n()
  const { topic } = useParams()
  const space = useSpace()
  return <main className="wb-main user-guide-page user-guide-context">
    <PageHead variant="page"><h1 className="wb-page-title">{t('guide.workbench')}</h1></PageHead>
    <div className="user-guide-scroll wb-content-frame"><UserGuide sources={articles} basePath={space.href('/help')} slug={topic} groups={[
      { name: t('guide.start'), slugs: ['workspaces', 'conversations', 'agents', 'conversation-artifacts', 'mcp-server'] },
      { name: t('guide.data'), slugs: ['datasets-and-sql', 'data-definitions', 'prometheus'] },
      { name: t('guide.artifacts'), slugs: ['dashboards', 'dashboard-filters', 'documents', 'html-documents'] },
      { name: t('guide.resources'), slugs: ['handbook', 'external-tools'] },
      { name: t('guide.automation'), slugs: ['schedules', 'wecom', 'webhooks-and-outbound'] },
    ]} /></div>
  </main>
}
