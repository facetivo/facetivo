import { Field, IconButton, Select } from '@console/components/ui'
import { CloseIcon, UserIcon, UsersIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import type { DatasourceGrant } from '@console/types'
import { DatasetDomainPrincipalPicker, principalKey } from '../datasets/DatasetDomainPrincipalPicker'

export function ConnectionAccess({ restricted, setRestricted, personal, removePersonal, grants, setGrants, disabled, error }: {
  restricted: boolean
  setRestricted: (value: boolean) => void
  personal: boolean
  removePersonal: () => void
  grants: DatasourceGrant[]
  setGrants: (grants: DatasourceGrant[]) => void
  disabled: boolean
  error?: string
}) {
  const { t } = useI18n()
  const chosen = new Set(grants.map(principalKey))

  return <>
    <Field label={t('prometheus.accessScope')} hint={t(restricted ? 'prometheus.restrictedHelp' : 'prometheus.openHelp')} error={error}>
      <Select value={restricted ? 'restricted' : 'open'} disabled={disabled}
        onChange={(event) => setRestricted(event.target.value === 'restricted')}>
        <option value="open">{t('prometheus.openAccess')}</option>
        <option value="restricted">{t('prometheus.restrictedAccess')}</option>
      </Select>
    </Field>
    {restricted ? <>
      <DatasetDomainPrincipalPicker chosen={chosen} disabled={disabled}
        onSelect={(grant) => setGrants([...grants, grant])}>
        {grants.length || personal ? <ul className="prometheus-access-list" aria-label={t('prometheus.allowedPrincipals')}>
          {personal ? <li>
            <UserIcon size={15} />
            <span>{t('prometheus.allPersonal')}</span>
            <IconButton type="button" disabled={disabled} label={t('datasource.grantRemove', { name: t('prometheus.allPersonal') })}
              onClick={removePersonal}><CloseIcon size={14} /></IconButton>
          </li> : null}
          {grants.map((grant) => {
            const name = grant.name ?? t(grant.principalType === 'group' ? 'datasource.grantsGroups' : 'datasource.grantsPeople')
            const Kind = grant.principalType === 'group' ? UsersIcon : UserIcon
            return <li key={principalKey(grant)}>
              <Kind size={15} />
              <span title={name}>{name}</span>
              <IconButton type="button" disabled={disabled} label={t('datasource.grantRemove', { name })}
                onClick={() => setGrants(grants.filter((item) => principalKey(item) !== principalKey(grant)))}><CloseIcon size={14} /></IconButton>
            </li>
          })}
        </ul> : <p className="field-hint prometheus-access-empty">{t('prometheus.adminOnlyHelp')}</p>}
      </DatasetDomainPrincipalPicker>
    </> : null}
  </>
}
