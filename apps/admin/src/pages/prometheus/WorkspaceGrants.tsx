import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Input, Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { adminApi } from '@console/lib/api'
import type { Group } from '@console/types'

async function workspaceOptions() {
  const result: Group[] = []
  for (let page = 1; ; page += 1) {
    const response = await adminApi.listGroups({ page, pageSize: 100 })
    result.push(...response.items)
    if (result.length >= response.total || response.items.length === 0) return result
  }
}

export function WorkspaceGrants({ personal, setPersonal, groupIds, setGroupIds, disabled, error }: {
  personal: boolean
  setPersonal: (value: boolean) => void
  groupIds: string[]
  setGroupIds: (action: (values: string[]) => string[]) => void
  disabled: boolean
  error?: string
}) {
  const { t, errorText } = useI18n()
  const [search, setSearch] = useState('')
  const workspaces = useQuery({ queryKey: ['prometheus', 'workspaces'], queryFn: workspaceOptions })
  const term = search.trim().toLocaleLowerCase()
  const options = (workspaces.data ?? []).filter((group) => groupIds.includes(group.id) || group.name.toLocaleLowerCase().includes(term))

  return (
    <fieldset className="prometheus-workspaces">
      <legend>{t('prometheus.workspaces')}</legend>
      <label className="prometheus-check">
        <input type="checkbox" checked={personal} disabled={disabled} onChange={(e) => setPersonal(e.target.checked)} />
        {t('prometheus.allPersonal')}
      </label>
      {workspaces.isPending ? <Spinner /> : workspaces.isError
        ? <p className="field-error" role="alert">{errorText(workspaces.error)}</p>
        : <>
          {workspaces.data.length > 0 ? <Input aria-label={t('prometheus.searchWorkspaces')}
            placeholder={t('prometheus.searchWorkspaces')} value={search} onChange={(e) => setSearch(e.target.value)} /> : null}
          <div className="prometheus-workspace-list">
            {options.map((group) => <label key={group.id} className="prometheus-check">
              <input type="checkbox" checked={groupIds.includes(group.id)} disabled={disabled} onChange={() => {
                setGroupIds((items) => {
                  const valid = items.filter((id) => workspaces.data.some((one) => one.id === id))
                  return valid.includes(group.id) ? valid.filter((id) => id !== group.id) : [...valid, group.id]
                })
              }} />
              <span title={group.name}>{group.name}</span>
            </label>)}
            {term && options.length === 0 ? <p>{t('prometheus.noMatches')}</p> : null}
          </div>
        </>}
      {error ? <p className="field-error" role="alert">{error}</p> : null}
    </fieldset>
  )
}
