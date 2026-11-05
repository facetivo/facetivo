import { useState } from 'react'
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
import { useHeadSlot, usePaneOpen, useUnsavedNavigation, WorkPane } from '../shell/Pane'

export function AgentsPage() {
  const { t, locale } = useI18n()
  const { agentId } = useParams()
  const navigate = useNavigate()
  const space = useSpace()
  const [dirty, setDirty] = useState(false)
  const navigation = useUnsavedNavigation(dirty)
  const [open, setOpen] = usePaneOpen('agents')
  const head = useHeadSlot()
  const agentsQuery = useQuery({ queryKey: ['agents'], queryFn: api.listAgents })
  const providers = useQuery({
    queryKey: ['providers'],
    queryFn: () => api.listProviders({ pageSize: 100 }),
  })
  const homeKey = space.personal ? '' : space.key
  const agents = (agentsQuery.data?.items ?? []).filter((one) => (one.groupId ?? '') === homeKey)
  const homeName = space.group?.name ?? t('spaces.personal')
  const creating = agentId === 'new'
  const listHref = space.href('/agents')
  const showList = () => navigate(listHref)
  const openNewAgent = () => { if (!creating) navigate(space.href('/agents/new')) }
  const pending = navigation.blocker.state === 'blocked' ? navigation.blocker.location.pathname : null

  return (
    <>
      <WorkPane
        label={t('agents.title')}
        listHref={listHref}
        onShowList={showList}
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
            onSelect={(id) => { if (id !== agentId) navigate(space.href(`/agents/${id}`)) }}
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
              if (creating) navigation.afterSave(space.href(`/agents/${agent.id}`), { replace: true })
            }}
            onDeleted={() => { setDirty(false); navigation.afterSave(listHref) }}
            onStartChat={(conversationId, groupId) => {
              setDirty(false)
              // The thread belongs to the agent's space, not to the one it was opened from: going
              // to the current space would land on a page whose list does not hold it.
              const href =
                groupId && groupId !== space.key
                  ? `/s/${groupId}/c/${conversationId}`
                  : space.href(`/c/${conversationId}`)
              navigation.afterSave(href)
            }}
            onBack={showList}
          />
        ) : (
          <div className="ag-empty-main">
            <span className="ag-empty-glyph"><RobotIcon size={26} /></span>
            <h1 className="ag-empty-title">{t('agents.landingTitle')}</h1>
            <p className="ag-empty-text">{t('agents.landingDescription')}</p>
            <Button variant="primary" icon={<PlusIcon size={14} />} onClick={openNewAgent}>
              {t('agents.new')}
            </Button>
          </div>
        )}
      </WorkPane>
      <Modal
        open={navigation.blocker.state === 'blocked'}
        onClose={navigation.cancel}
        title={t('agents.unsavedTitle')}
        description={t('agents.unsavedDescription')}
        footer={
          <>
            <Button variant="secondary" onClick={navigation.cancel}>{t('agents.keepEditing')}</Button>
            <Button variant="danger" onClick={navigation.discard}>{t('agents.discard')}</Button>
          </>
        }
      >
        {pending ? <p className="ag-modal-name">{(() => {
          const agent = agents.find((item) => space.href(`/agents/${item.id}`) === pending)
          return agent ? localizedText(agent.name, agent.defaultLocale, locale) : ''
        })()}</p> : null}
      </Modal>
    </>
  )
}
