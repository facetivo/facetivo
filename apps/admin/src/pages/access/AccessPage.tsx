import { useState } from 'react'
import { Tabs } from '@console/components/ui'
import { GroupsTab } from '../../components/access/GroupsTab'
import { RolesTab } from '../../components/access/RolesTab'
import { GroupDialog } from '../../components/access/GroupDialog'
import { useI18n } from '@console/i18n'

type Tab = 'roles' | 'groups'

export function AccessPage() {
  const { t } = useI18n()
  const [tab, setTab] = useState<Tab>('roles')
  const [creating, setCreating] = useState(false)

  return (
    <div className="access-page" role="region" aria-label={t('nav.access')}>
      <Tabs
        value={tab}
        onChange={(value) => setTab(value)}
        label={t('nav.access')}
        items={[
          { value: 'roles', label: t('access.tabRoles') },
          { value: 'groups', label: t('access.tabGroups') },
        ]}
      />

      <div className="access-body">
        {tab === 'roles' ? <RolesTab /> : <GroupsTab onCreate={() => setCreating(true)} />}
      </div>

      <GroupDialog open={creating} group={null} onClose={() => setCreating(false)} />
    </div>
  )
}
