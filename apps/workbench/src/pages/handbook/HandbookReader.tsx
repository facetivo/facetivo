import { lazy, Suspense } from 'react'
import { Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import type { Brief, Preset } from '@console/types'

const Markdown = lazy(() => import('../../components/content/Markdown'))

function externalSource(value: string) {
  try {
    const url = new URL(value)
    return ['http:', 'https:'].includes(url.protocol) ? url.href : undefined
  } catch { return undefined }
}

export function HandbookReader({ item }: { item: Brief | Preset }) {
  const { t } = useI18n()
  const brief = 'published' in item ? item : undefined
  const source = brief?.source ? externalSource(brief.source) : undefined
  const hasDetails = !brief || !brief.published || brief.source || brief.applicability || brief.effectiveFrom || brief.effectiveUntil
  return <article className="handbook-reader wb-content-frame">
    {hasDetails ? <dl className="handbook-reader-details">
      {brief ? <>
        {!brief.published ? <div><dt>{t('handbook.publishing')}</dt><dd>{t('handbook.draft')}</dd></div> : null}
        {brief.source ? <div><dt>{t('handbook.source')}</dt><dd>{source ?
          <a href={source} target="_blank" rel="noreferrer">{brief.source}</a> : brief.source}</dd></div> : null}
        {brief.applicability ? <div><dt>{t('handbook.applicability')}</dt><dd>{brief.applicability}</dd></div> : null}
        {brief.effectiveFrom ? <div><dt>{t('handbook.effectiveFrom')}</dt><dd><time dateTime={brief.effectiveFrom}>{brief.effectiveFrom}</time></dd></div> : null}
        {brief.effectiveUntil ? <div><dt>{t('handbook.effectiveUntil')}</dt><dd><time dateTime={brief.effectiveUntil}>{brief.effectiveUntil}</time></dd></div> : null}
      </> : 'key' in item ? <div><dt>{t('presets.key')}</dt><dd><code>/{item.key}</code></dd></div> : null}
    </dl> : null}
    <Suspense fallback={<div role="status"><Spinner /></div>}><Markdown text={item.body} charts={false} /></Suspense>
  </article>
}
