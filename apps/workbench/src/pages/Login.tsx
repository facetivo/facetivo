import { useLocation } from 'react-router-dom'
import { SignInScreen } from '@console/components/AccountScreen'
import { useTheme } from '@console/state/theme'
import { rememberMCPConsent } from '../routing/mcpConsent'

export function LoginPage() {
  const { choice, setChoice } = useTheme()
  const location = useLocation()
  return <SignInScreen app="workbench" theme={choice}
    toggleTheme={() => setChoice(choice === 'dark' ? 'light' : 'dark')}
    beforeRedirect={() => rememberMCPConsent(location.search)} />
}
