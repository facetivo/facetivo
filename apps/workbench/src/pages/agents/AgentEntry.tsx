import { useEffect, useRef } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { press } from '@console/lib/analytics'
import { workbenchApi as api } from '@console/lib/api'
import { useToast } from '@console/state/toast'
import { spaceHref, spaceKeyOf, useSpace } from '../../state/space'
import { workspaceRouteID } from '../../routing/workspaceUrl'

/**
 * An agent's own address: the page a link to an agent opens.
 *
 * It starts a chat, which is what every other way of reaching an agent does too — there is no page
 * that shows one agent's threads, so "the last one this reader had with it" was a lookup with
 * nothing behind it, and it opened threads written before a thread had to live in the agent's space.
 */
export function AgentEntry() {
  const agentId = workspaceRouteID(useParams().agentId)
  const navigate = useNavigate()
  const space = useSpace()
  const { push } = useToast()
  const { t, errorText } = useI18n()
  const started = useRef(false)

  useEffect(() => {
    if (!agentId || started.current) return
    started.current = true
    // Opening an agent's own address is what running it means: it starts a conversation for this
    // person with this agent, with nothing typed.
    press('agent.run')
    void (async () => {
      try {
        // The thread that comes back says which space it belongs to, not the address this was
        // opened from: a link kept in a bookmark, or opened from another space, still lands where
        // the conversation is.
        const { conversation } = await api.startAgentConversation(agentId)
        navigate(spaceHref(spaceKeyOf(conversation.groupId), `/c/${conversation.id}`), {
          replace: true,
        })
      } catch (failure) {
        push('error', t('agents.startChat'), errorText(failure))
        navigate(space.href('/agents'), { replace: true })
      }
    })()
  }, [agentId, navigate, push, space, t, errorText])

  return (
    <div className="panel-loading">
      <Spinner />
    </div>
  )
}
