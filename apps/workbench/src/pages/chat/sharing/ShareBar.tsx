import { useI18n } from '@console/i18n'
import { Button } from '@console/components/ui'

// The strip a selection is made in. It takes the composer's place rather than adding a row: while
// you are ticking messages, typing is not what you are doing, and the place your hands already are
// is the place the count belongs.
export function ShareBar({ count, total, onToggleAll, onCancel, onNext }: {
  count: number
  /** How many messages could be picked at all, so "select all" knows what all means. */
  total: number
  onToggleAll: () => void
  onCancel: () => void
  onNext: () => void
}) {
  const { t } = useI18n()
  return (
    <div className="wb-share-bar">
      <span className="wb-share-count" role="status">{t('shared.selected', { count })}</span>
      <span className="wb-field-hint">{t('shared.pickHint')}</span>
      <span className="wb-header-spacer" />
      <Button variant="ghost" onClick={onToggleAll} disabled={total === 0}>
        {count === total && total > 0 ? t('shared.clearAll') : t('shared.selectAll')}
      </Button>
      <Button variant="ghost" onClick={onCancel}>{t('shared.cancel')}</Button>
      <Button variant="primary" disabled={count === 0} onClick={onNext}>{t('shared.next')}</Button>
    </div>
  )
}
