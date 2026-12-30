import { PasswordScreen } from '@console/components/AccountScreen'
import { useAuth } from '@console/state/auth'
import { useTheme } from '@console/state/theme'
import { workbenchApi as api } from '@console/lib/api'

export function FirstPasswordPage() {
  const { refresh } = useAuth()
  const { choice, setChoice } = useTheme()
  return <PasswordScreen app="workbench" theme={choice}
    toggleTheme={() => setChoice(choice === 'dark' ? 'light' : 'dark')}
    changePassword={async (current, next) => {
      await api.changePassword(current, next)
      // The same session can enter the workspace once the account flag clears.
      await refresh()
    }} />
}
