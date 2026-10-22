import { useI18n } from '@console/i18n'
import { catalogs, locales } from '@console/i18n/locales'
import type { Locale } from '@console/i18n/locales'

/**
 * Which language the name and the description below are written in.
 *
 * One switch for the whole detail row, the way an agent's editor has one for the whole page: a
 * display name and a description are two spellings of the same content, not two fields that happen
 * to carry a language each. It sits directly above the two fields it governs.
 *
 * The badge marks the dataset's own default language — where a reader lands when their own language
 * has nothing — and the dot marks a language that already has something written in it. The line
 * beneath says what an empty field falls back to, because "prints the column's name" and "prints
 * the default language's label" are two different answers to the same empty box.
 */
export function ContentLanguageTabs({
  value,
  defaultLocale,
  onChange,
  written,
}: {
  value: Locale
  defaultLocale: Locale
  onChange: (next: Locale) => void
  written: (language: Locale) => boolean
}) {
  const { t } = useI18n()

  return (
    <div className="lang-bar">
      <div className="lang-bar-row">
        <span className="lang-bar-label">{t('datasets.contentLanguage')}</span>
        <div className="lang-tabs" role="tablist" aria-label={t('datasets.contentLanguage')}>
          {locales.map((language) => (
            <button
              key={language}
              type="button"
              role="tab"
              aria-selected={value === language}
              className="lang-tab"
              onClick={() => onChange(language)}
            >
              {catalogs[language].name}
              {language === defaultLocale ? (
                <span className="lang-tab-default">{t('datasets.defaultBadge')}</span>
              ) : null}
              {written(language) ? <span className="lang-tab-dot" /> : null}
            </button>
          ))}
        </div>
      </div>
      <p className="lang-bar-hint">{t('datasets.contentLanguageHint')}</p>
    </div>
  )
}
