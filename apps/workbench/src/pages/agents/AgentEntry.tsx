import { useEffect, useRef } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { api } from '@console/lib/api'
import { useToast } from '@console/state/toast'
import { useSpace } from '../../state/space'

/**
 * An agent's own address: the page a link to an agent opens.
 *
 * It continues the last thread this reader had with the agent, and starts one only when there is
 * none — an address worth sharing is one that comes back to where the conversation was, not one
 * that makes a new one every time it is clicked.
 */
export function AgentEntry() {
  const { agentId } = useParams()
  const navigate = useNavigate()
  const space = useSpace()
  const { push } = useToast()
  const { t, errorText } = useI18n()
  const started = useRef(false)

  useEffect(() => {
    if (!agentId || started.current) return
    started.current = true
    void (async () => {
      try {
        const { conversationId } = await api.latestAgentConversation(agentId)
        const id =
          conversationId || (await api.startAgentConversation(agentId)).conversation.id
        navigate(space.href(`/c/${id}`), { replace: true })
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
