import type { I18n } from '@console/i18n'

export function briefValidationMessage(message: string, t: I18n['t']): string {
  if (message === 'This field is required.') return t('handbook.fieldRequired')
  if (message === 'Remove invalid control characters.') return t('handbook.invalidControlCharacters')
  if (message === 'Use a valid date in YYYY-MM-DD format.') return t('handbook.invalidDate')
  if (message === 'The end date must be on or after the start date.') return t('handbook.invalidDates')
  const tooLong = /^Use at most (\d+) characters\.$/.exec(message)
  return tooLong ? t('handbook.fieldTooLong', { count: Number(tooLong[1]) }) : message
}
