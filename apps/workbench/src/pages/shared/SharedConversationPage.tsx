import { useQuery } from '@tanstack/react-query'
import { useParams } from 'react-router-dom'
import { ApiError, workbenchApi as api } from '@console/lib/api'
import { WORKBENCH_API } from '@console/lib/apiPaths'
import { useI18n } from '@console/i18n'
import { Button, Spinner } from '@console/components/ui'
import { WorkbenchBrand } from '../../components/WorkbenchBrand'
import Markdown from '../../components/content/Markdown'
import InlineMessage from '../chat/thread/InlineMessage'
import { inlineTags, PICTURE_TAG } from '@console/lib/inlineTags'
import { withoutMessageDashboard } from '../chat/artifacts/artifactReference'

// A share is read by whoever holds the link, so this page has no account behind it and nothing to
// do: no composer, no sidebar, no ask. It draws what was published, in the order it happened, in the
// same column and the same type as the conversation it came from — a reader should not have to learn
// a second way of reading the same thing.
export function SharedConversationPage() {
  const { t, date } = useI18n()
  const { token = '' } = useParams()
  const share = useQuery({
    queryKey: ['shared', token],
    queryFn: () => api.sharedConversation(token),
    retry: false,
    enabled: token.length > 0,
  })
  const data = share.data?.share
  const unavailable = share.error instanceof ApiError && [404, 410].includes(share.error.status)
  return (
    <main className="wb-shared">
      <div className="wb-account-brand"><WorkbenchBrand full /></div>
      {!data && share.isFetching ? <div className="wb-shared-state" role="status"><Spinner />{t('shared.loading')}</div>
        : !data ? (
          <div className="wb-shared-state">
            <div role="alert">
              <h1 className="wb-shared-title">{t(unavailable ? 'shared.unavailable' : 'shared.loadFailed')}</h1>
              <p className="wb-settings-hint">{t(unavailable ? 'shared.unavailableHint' : 'shared.loadRetryHint')}</p>
            </div>
            {!unavailable ? <Button size="sm" onClick={() => void share.refetch()}>{t('common.retry')}</Button> : null}
          </div>
        ) : (
          <div className="wb-thread">
            <header className="wb-shared-head">
              <h1 className="wb-shared-title">{data.title}</h1>
              <p className="wb-settings-hint">
                {t('shared.readOnly')} · {t('shared.expiresOn', { date: date(data.expiresAt) })}
              </p>
            </header>
            {data.items.map((item) => item.role === 'user'
              ? <article className="wb-msg wb-msg-user" key={item.position}>
                <div className="wb-turn">
                  <div className="wb-bubble">
                    {/* A message that points at a picture draws it through this link's own copies:
                        the reader has no right to the conversation's objects. */}
                    {inlineTags(item.content).some((one) => one.tag === PICTURE_TAG)
                      ? <InlineMessage content={withoutMessageDashboard(item.content)}
                        objectUrl={(id) => `${WORKBENCH_API}/shared/${encodeURIComponent(token)}/objects/${encodeURIComponent(id)}`} />
                      : withoutMessageDashboard(item.content)}
                  </div>
                </div>
              </article>
              : <article className="wb-msg wb-msg-agent" key={item.position}>
                <div className="wb-turn">
                  {item.role === 'tool_result'
                    ? <ToolResult content={item.content} name={item.tools?.[0]?.name} />
                    : <Markdown text={item.content} charts={false} />}
                </div>
              </article>
            )}
          </div>
        )}
    </main>
  )
}

// A tool's answer is data, not prose: folded away under the name of the call that asked for it, the
// same way the conversation shows it, so a reader sees the reply first and the table when they want
// it.
function ToolResult({ content, name }: { content: string; name?: string }) {
  const { t } = useI18n()
  return <details className="wb-shared-tool">
    <summary>{name || t('shared.result')}</summary>
    <pre className="wb-shared-code">{content}</pre>
  </details>
}
