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
import { useSpace } from '../../state/space'
import { useShell } from '../shell/Shell'
import { useHeadSlot, usePaneOpen, WorkPane } from '../shell/Pane'

// Agents: a saved way of working. The list, the blank editor and one agent's editor are three
// states of one address, so the back button means what it looks like.
export function AgentsPage() {
  const { t, locale } = useI18n()
  const { agentId } = useParams()
  const navigate = useNavigate()
  const space = useSpace()
  const { setLeaveGate } = useShell()
  const [dirty, setDirty] = useState(false)
  // What a dirty editor is waiting to do instead of losing its changes: another agent, a new one,
  // or the conversation list. It is a path rather than a callback, so the dialog can say where it
  // is going — and it is the shell that asked, so the answer is a navigation. The path is kept
  // without the space in front: everything here stays inside the space it started in.
  const [pending, setPending] = useState<string | null>(null)
  const [open, setOpen] = usePaneOpen('agents')
  const head = useHeadSlot()

  const base = space.href()
  const local = useCallback(
    (path: string) => (path === base ? '' : path.startsWith(base + '/') ? path.slice(base.length) : path),
    [base],
  )

  const agentsQuery = useQuery({
    queryKey: ['agents'],
    queryFn: api.listAgents,
  })
  const providers = useQuery({
    queryKey: ['providers'],
    queryFn: () => api.listProviders({ pageSize: 100 }),
  })

  // An agent sits in one space: the group it names, or — naming none — its author's own. What the
  // page draws is this space's agents, which is the same question the address already answered.
  const homeKey = space.personal ? '' : space.key
  const agents = (agentsQuery.data?.items ?? []).filter((one) => (one.groupId ?? '') === homeKey)
  const homeName = space.group?.name ?? t('spaces.personal')

  const creating = agentId === 'new'

  // Walking out of an unsaved editor is the shell's question to ask, not the section's: the rail is
  // outside this page, and a page cannot intercept a button it does not draw.
  useEffect(() => {
    if (!dirty) {
      setLeaveGate(null)
      return
    }
    setLeaveGate((next: string) => {
      setPending(local(next))
      return false
    })
    return () => setLeaveGate(null)
  }, [dirty, setLeaveGate, local])

  const openAgent = useCallback(
    (id: string) => {
      if (id === agentId) return
      if (dirty) {
        setPending(`/agents/${id}`)
        return
      }
      navigate(space.href(`/agents/${id}`))
    },
    [agentId, dirty, navigate, space],
  )

  const openNewAgent = useCallback(() => {
    if (creating) return
    if (dirty) {
      setPending('/agents/new')
      return
    }
    navigate(space.href('/agents/new'))
  }, [creating, dirty, navigate, space])

  const resolvePending = (discard: boolean) => {
    const target = pending
    setPending(null)
    if (!discard || target === null) return
    setDirty(false)
    navigate(space.href(target))
  }

  return (
    <>
      <WorkPane
        label={t('agents.title')}
        open={open}
        onOpenChange={setOpen}
        headSlot={head}
        head={agentId ? null : <h1 className="wb-page-title">{t('agents.title')}</h1>}
        panel={
          <AgentsPanel
            items={agents}
            loading={agentsQuery.isPending}
            activeId={agentId ?? null}
            creating={creating}
            onSelect={openAgent}
            onNew={openNewAgent}
          />
        }
      >
        {agentId ? (
          <AgentEditor
            key={agentId}
            agentId={creating ? undefined : agentId}
            providers={providers.data?.items ?? []}
            home={homeKey}
            homeName={homeName}
            headSlot={head.node}
            onDirtyChange={setDirty}
            onSaved={(agent) => {
              setDirty(false)
              if (creating) navigate(space.href(`/agents/${agent.id}`), { replace: true })
            }}
            onDeleted={() => {
              setDirty(false)
              navigate(space.href('/agents'))
            }}
            onStartChat={(conversationId) => {
              setDirty(false)
              navigate(space.href(`/c/${conversationId}`))
            }}
            onBack={() => {
              setDirty(false)
              navigate(space.href('/agents'))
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
      </WorkPane>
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
        {pending && !pending.endsWith('/new') && pending !== '' ? (
          <p className="ag-modal-name">
            {(() => {
              const agent = agents.find((item) => `/agents/${item.id}` === pending)
              return agent ? localizedText(agent.name, agent.defaultLocale, locale) : ''
            })()}
          </p>
        ) : null}
      </Modal>
    </>
  )
}
