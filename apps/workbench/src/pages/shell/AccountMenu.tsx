import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Avatar, Button, Field, Input, Menu, Modal, Select } from '@console/components/ui'
import { ConnectorIcon, LogOutIcon, SettingsIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { useAuth } from '@console/state/auth'
import { useTheme } from '@console/state/theme'
import { useToast } from '@console/state/toast'
import { catalogs } from '@console/i18n/locales'
import { workbenchApi as api } from '@console/lib/api'
import { useSpace } from '../../state/space'
import { DiscardChangesDialog } from '../../components/DiscardChangesDialog'

export function AccountMenu() {
  const { t, errorText } = useI18n()
  const { user, logout } = useAuth()
  const { push } = useToast()
  const navigate = useNavigate()
  const space = useSpace()
  const [preferences, setPreferences] = useState(false)
  const [leaving, setLeaving] = useState(false)
  if (!user) return null
  const signOut = async () => {
    setLeaving(true)
    try { await logout() } catch (error) { push('error', t('common.failed'), errorText(error)) }
    finally { setLeaving(false) }
  }
  return <>
    <Menu label={t('layout.accountMenu')} panelWidth={232}
      trigger={<span className="wb-account-trigger"><Avatar name={user.name} size={28} plain /></span>}
      header={<><p className="menu-panel-header-name">{user.name}</p><p className="menu-panel-header-meta">{user.email || `@${user.username}`}</p></>}
      items={[
        { label: t('account.preferences'), icon: <SettingsIcon size={15} />, onSelect: () => setPreferences(true) },
        { label: t('connector.title'), icon: <ConnectorIcon size={15} />, onSelect: () => navigate(space.href('/integrations/connections')) },
        { label: t('layout.signOut'), icon: <LogOutIcon size={15} />, disabled: leaving, onSelect: () => { void signOut() } },
      ]} />
    {preferences ? <Preferences onClose={() => setPreferences(false)} /> : null}
  </>
}

function Preferences({ onClose }: { onClose: () => void }) {
  const { t, errorText, locale, setLocale } = useI18n()
  const { user, config, applyUser } = useAuth()
  const { choice, setChoice } = useTheme()
  const [name, setName] = useState(user?.name ?? '')
  const [currentPassword, setCurrentPassword] = useState('')
  const [password, setPassword] = useState('')
  const [confirmation, setConfirmation] = useState('')
  const [saving, setSaving] = useState(false)
  const [failure, setFailure] = useState('')
  const [saved, setSaved] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const dirty = name.trim() !== user?.name || Boolean(password || currentPassword || confirmation)
  const save = async () => {
    if (!user || saving) return
    setFailure('')
    if ((password || confirmation || currentPassword) && (!password || password !== confirmation || password.length < 8 || !currentPassword)) { setFailure(t('account.passwordValidation')); return }
    setSaving(true)
    try {
      if (name.trim() !== user.name) { const result = await api.updateProfile(name.trim()); applyUser(result.user) }
      if (password) { await api.changePassword(currentPassword, password); setCurrentPassword(''); setPassword(''); setConfirmation('') }
      setSaved(true)
    } catch (error) { setFailure(errorText(error)) }
    finally { setSaving(false) }
  }
  const close = () => { if (!saving) { if (dirty) setConfirming(true); else onClose() } }
  return <><Modal open busy={saving} onClose={close}
    title={t('account.preferences')} size="md"
    footer={<Button loading={saving} disabled={!dirty || !name.trim()} variant="primary" onClick={() => void save()}>{t('common.save')}</Button>}>
    <div className="dialog-stack">
      <Field label={t('account.name')}><Input value={name} disabled={saving} onChange={(event) => { setName(event.target.value); setSaved(false) }} /></Field>
      <div className="wb-preference-options">
        <Field label={t('layout.language')}><Select value={locale} onChange={(event) => { const next = event.target.value; if (next === 'en' || next === 'zh') setLocale(next) }}>
          {Object.entries(catalogs).map(([code, one]) => <option key={code} value={code}>{one.name}</option>)}
        </Select></Field>
        <Field label={t('layout.appearance')}><Select value={choice} onChange={(event) => { if (event.target.value === 'light' || event.target.value === 'dark') setChoice(event.target.value) }}>
          <option value="light">{t('layout.themeLight')}</option><option value="dark">{t('layout.themeDark')}</option>
        </Select></Field>
      </div>
      {config?.mode === 'standalone' ? <details className="wb-password-settings">
        <summary>{t('layout.changePassword')}</summary>
        <div className="dialog-stack">
          <Field label={t('account.currentPassword')}><Input type="password" autoComplete="current-password" disabled={saving} value={currentPassword} onChange={(event) => setCurrentPassword(event.target.value)} /></Field>
          <Field label={t('account.newPassword')} hint={t('account.passwordHint')}><Input type="password" autoComplete="new-password" disabled={saving} value={password} onChange={(event) => setPassword(event.target.value)} /></Field>
          <Field label={t('account.confirmPassword')}><Input type="password" autoComplete="new-password" disabled={saving} value={confirmation} onChange={(event) => setConfirmation(event.target.value)} /></Field>
        </div>
      </details> : null}
      {failure ? <p className="field-error" role="alert">{failure}</p> : null}
      {saved ? <p className="wb-settings-note" role="status">{t('common.saved')}</p> : null}
    </div>
  </Modal>
  <DiscardChangesDialog open={confirming} onKeepEditing={() => setConfirming(false)} onDiscard={onClose} /></>
}
