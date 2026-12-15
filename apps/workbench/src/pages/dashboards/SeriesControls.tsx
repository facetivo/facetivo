import { useI18n } from '@console/i18n'

/** A choice of a few words, side by side: the words are the control. */
export function Seg<V extends string>({
  value,
  options,
  onChange,
  label,
}: {
  value: V
  options: { value: V; text: string }[]
  onChange: (value: V) => void
  label: string
}) {
  return (
    <div className="wb-seg" role="radiogroup" aria-label={label}>
      {options.map((one, index) => (
        <button
          key={one.value}
          type="button"
          role="radio"
          tabIndex={one.value === value ? 0 : -1}
          onKeyDown={(event) => {
            const step = ['ArrowLeft', 'ArrowUp'].includes(event.key) ? -1 : ['ArrowRight', 'ArrowDown'].includes(event.key) ? 1 : 0
            if (!step) return
            event.preventDefault()
            const next = (index + step + options.length) % options.length
            event.currentTarget.parentElement?.querySelectorAll('button')[next]?.focus()
            onChange(options[next].value)
          }}
          aria-checked={one.value === value}
          data-on={one.value === value ? '' : undefined}
          onClick={() => onChange(one.value)}
        >
          {one.text}
        </button>
      ))}
    </div>
  )
}

export function SeriesControls({ name, type, axis, onType, onAxis }: {
  name: string
  type?: 'bar' | 'line'
  axis?: 'left' | 'right'
  onType?: (type: 'bar' | 'line') => void
  onAxis?: (axis: 'left' | 'right') => void
}) {
  const { t } = useI18n()
  return <>
    {onType && type ? <Seg label={t('dashboards.seriesType', { name })} value={type}
      options={[{ value: 'bar', text: t('dashboards.chartBar') }, { value: 'line', text: t('dashboards.chartLine') }]}
      onChange={onType} /> : null}
    {onAxis && axis ? <Seg label={t('dashboards.seriesAxis', { name })} value={axis}
      options={[{ value: 'left', text: t('dashboards.axisLeft') }, { value: 'right', text: t('dashboards.axisRight') }]}
      onChange={onAxis} /> : null}
  </>
}
