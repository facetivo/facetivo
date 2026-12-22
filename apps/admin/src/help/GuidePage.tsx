import { useParams } from 'react-router-dom'
import { useI18n } from '@console/i18n'
import { useContainerWidth, usePanelResize } from '@console/components/PanelResize'
import { UserGuide } from '@console/components/UserGuide'

const articles = import.meta.glob<string>('./articles/*.md', { eager: true, query: '?raw', import: 'default' })

export default function GuidePage() {
  const { t } = useI18n()
  const { topic } = useParams()
  const guide = useContainerWidth<HTMLDivElement>()
  const sidebarResize = usePanelResize({
    storageKey: 'facetivo.admin.width.guide', availableWidth: guide.width,
    initialWidth: 240, minWidth: 176, maxWidth: 440, contentMinWidth: 416,
  })
  return <div ref={guide.ref} className="user-guide-context"><UserGuide sidebarResize={sidebarResize} sources={articles} basePath="/help" slug={topic} groups={[
    { name: t('guide.start'), slugs: ['getting-started'] },
    { name: t('guide.access'), slugs: ['users', 'roles-and-groups'] },
    { name: t('guide.models'), slugs: ['providers'] },
    { name: t('guide.data'), slugs: ['datasources', 'native-sql', 'datasets', 'domains-and-access', 'prometheus'] },
    { name: t('guide.platform'), slugs: ['audit-and-usage', 'content-language'] },
  ]} /></div>
}
