import { useI18n } from '../i18n'
import { catalogs, locales } from '../i18n/locales'
import { useIconHint } from './IconHints'
import { GlobeIcon, MoonIcon, SunIcon } from './icons'
import { IconButton } from './ui'

export interface AppearanceProps {
  theme: 'light' | 'dark'
  toggleTheme: () => void
}

export function AppearanceControls({ theme, toggleTheme }: AppearanceProps) {
  const { locale, setLocale, t } = useI18n()
  const next = locales[(locales.indexOf(locale) + 1) % locales.length]
  const language = t('layout.language')
  const hint = useIconHint(language)
  return <>
    <button type="button" className="locale-switch" aria-label={`${language} · ${catalogs[next].name}`}
      {...hint} onClick={() => setLocale(next)}>
      <GlobeIcon size={16} /><span lang={next}>{catalogs[next].name}</span>
    </button>
    <IconButton type="button" label={theme === 'dark' ? t('layout.themeLight') : t('layout.themeDark')} onClick={toggleTheme}>
      {theme === 'dark' ? <SunIcon size={18} /> : <MoonIcon size={18} />}
    </IconButton>
  </>
}
