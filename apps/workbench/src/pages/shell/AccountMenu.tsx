import { Avatar, Menu } from '@console/components/ui'
import { LogOutIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { useAuth } from '@console/state/auth'
import { useTheme } from '@console/state/theme'
import type { ThemeChoice } from '@console/state/theme'

// Who is signed in, and the two choices that belong to a person rather than to a page: the
// language it speaks and the light it is read in.
//
// It lives in its own file because it has two homes. On a wide screen it sits at the foot of the
// sidebar; on a phone there is no sidebar, and hiding that column took the language and the theme
// with it — the toolbar carries the same menu instead.
export function AccountMenu({ flat = false }: { flat?: boolean }) {
  const { t } = useI18n()
  const { user, logout } = useAuth()
  const { choice, setChoice } = useTheme()
  const { locale, setLocale } = useI18n()
  if (!user) return null
  return (
    <Menu
      label={t('layout.accountMenu')}
      panelWidth={232}
      trigger={
        <span className="wb-rail-account">
          <Avatar name={user.name} size={28} plain />
          {flat ? null : <span className="wb-rail-account-name">{user.name}</span>}
        </span>
      }
      header={
        <>
          <p className="menu-panel-header-name">{user.name}</p>
          <p className="menu-panel-header-meta">{user.email || `@${user.username}`}</p>
        </>
      }
      selects={[
        {
          label: t('layout.language'),
          value: locale,
          // A language names itself in itself: "Chinese" reads wrong to somebody reading Chinese.
          options: [
            { value: 'zh', label: '中文' },
            { value: 'en', label: 'English' },
          ],
          onChange: (next) => setLocale(next as typeof locale),
        },
        {
          label: t('layout.appearance'),
          value: choice,
          options: [
            { value: 'light', label: t('layout.themeLight') },
            { value: 'dark', label: t('layout.themeDark') },
          ],
          onChange: (next) => setChoice(next as ThemeChoice),
        },
      ]}
      items={[
        {
          label: t('layout.signOut'),
          icon: <LogOutIcon size={14} />,
          onSelect: () => logout(),
        },
      ]}
    />
  )
}
