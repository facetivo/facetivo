import { useCallback, useEffect, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { localizedText } from '@console/lib/text'
import { Button, Modal } from '@console/components/ui'
import { PlusIcon, RobotIcon } from '@console/components/icons'
import AgentsPanel from '../../components/agents/AgentsPanel'
import AgentEditor from '../../components/agents/AgentEditor'
import { PhoneMenuButton, useShell } from '../shell/Shell'

// Agents: a saved way of working. The list, the blank editor and one agent's editor are three
// states of one address, so the back button means what it looks like.
export function AgentsPage() {
  const { t, locale } = useI18n()
  const { agentId } = useParams()
  const navigate = useNavigate()
  const { toggleNav, setLeaveGate } = useShell()
  const [dirty, setDirty] = useState(false)
  // What a dirty editor is waiting to do instead of losing its changes: another agent, a new one,
  // or the conversation list. It is a path rather than a callback, so the dialog can say where it
  // is going — and it is the shell that asked, so the answer is a navigation.
  const [pending, setPending] = useState<string | null>(null)

  const agentsQuery = useQuery({
    queryKey: ['agents'],
    queryFn: api.listAgents,
  })
  const providers = useQuery({
    queryKey: ['providers'],
    queryFn: () => api.listProviders({ pageSize: 100 }),
  })
  // A new agent may be made in any group the author is in; the picker's empty slot is personal.
  const homesQuery = useQuery({
    queryKey: ['groups', 'mine', 'agent-homes'],
    queryFn: () => api.listGroups({ mine: '1', pageSize: 100 }),
  })

  const creating = agentId === 'new'

  // Walking out of an unsaved editor is the shell's question to ask, not the section's: the rail is
  // outside this page, and a page cannot intercept a button it does not draw.
  useEffect(() => {
    if (!dirty) {
      setLeaveGate(null)
      return
    }
    setLeaveGate((next: string) => {
      setPending(next)
      return false
    })
    return () => setLeaveGate(null)
  }, [dirty, setLeaveGate])

  const openAgent = useCallback(
    (id: string) => {
      if (id === agentId) return
      if (dirty) {
        setPending(`/agents/${id}`)
        return
      }
      navigate(`/agents/${id}`)
      // A phone shows the list as a drawer over the page: choosing an agent means being done with
      // the list, the same rule the conversation panel follows.
      if (window.innerWidth < 768) toggleNav()
    },
    [agentId, dirty, navigate, toggleNav],
  )

  const openNewAgent = useCallback(() => {
    if (creating) return
    if (dirty) {
      setPending('/agents/new')
      return
    }
    navigate('/agents/new')
    if (window.innerWidth < 768) toggleNav()
  }, [creating, dirty, navigate, toggleNav])

  const resolvePending = (discard: boolean) => {
    const target = pending
    setPending(null)
    if (!discard || target === null) return
    setDirty(false)
    navigate(target)
  }

  return (
    <>
      <div className="wb-panel">
        <AgentsPanel
          homes={(homesQuery.data?.items ?? []).map((one) => ({ id: one.id, name: one.name }))}
          items={agentsQuery.data?.items ?? []}
          loading={agentsQuery.isPending}
          activeId={agentId ?? null}
          creating={creating}
          onSelect={openAgent}
          onNew={openNewAgent}
          onCollapse={toggleNav}
        />
      </div>
      <main className="wb-main">
        <PhoneMenuButton floating />
        {agentId ? (
          <AgentEditor
            key={agentId}
            agentId={creating ? undefined : agentId}
            providers={providers.data?.items ?? []}
            homes={(homesQuery.data?.items ?? []).map((one) => ({ id: one.id, name: one.name }))}
            onDirtyChange={setDirty}
            onSaved={(agent) => {
              setDirty(false)
              if (creating) navigate(`/agents/${agent.id}`, { replace: true })
            }}
            onDeleted={() => {
              setDirty(false)
              navigate('/agents')
            }}
            onStartChat={(conversationId) => {
              setDirty(false)
              navigate(`/c/${conversationId}`)
            }}
            onBack={() => {
              setDirty(false)
              navigate('/agents')
            }}
          />
        ) : (
          <div className="ag-empty-main">
            <span className="ag-empty-glyph">
              <RobotIcon size={26} />
            </span>
            <h1 className="ag-empty-title">{t('agents.landingTitle')}</h1>
            <p className="ag-empty-text">{t('agents.landingDescription')}</p>
            <Button variant="primary" icon={<PlusIcon size={14} />} onClick={openNewAgent}>
              {t('agents.new')}
            </Button>
          </div>
        )}
      </main>
      <Modal
        open={pending !== null}
        onClose={() => setPending(null)}
        title={t('agents.unsavedTitle')}
        description={t('agents.unsavedDescription')}
        footer={
          <>
            <Button variant="secondary" onClick={() => setPending(null)}>
              {t('agents.keepEditing')}
            </Button>
            <Button variant="danger" onClick={() => resolvePending(true)}>
              {t('agents.discard')}
            </Button>
          </>
        }
      >
        {pending && !pending.endsWith('/new') && pending !== '/' ? (
          <p className="ag-modal-name">
            {(() => {
              const agent = agentsQuery.data?.items.find(
                (item) => `/agents/${item.id}` === pending,
              )
              return agent ? localizedText(agent.name, agent.defaultLocale, locale) : ''
            })()}
          </p>
        ) : null}
      </Modal>
    </>
  )
}
