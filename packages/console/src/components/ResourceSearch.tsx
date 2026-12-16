import { useRef, type RefObject } from 'react'
import { CloseIcon, SearchIcon } from './icons'
import { IconButton } from './ui'
import { useI18n } from '../i18n'

interface ResourceSearchProps {
  inputRef?: RefObject<HTMLInputElement | null>
  label: string
  placeholder?: string
  value: string
  onChange: (value: string) => void
}

export function ResourceSearch({ inputRef, label, placeholder = label, value, onChange }: ResourceSearchProps) {
  const { t } = useI18n()
  const localRef = useRef<HTMLInputElement>(null)
  const input = inputRef ?? localRef
  return (
    <div className="search-box resource-search">
      <SearchIcon size={15} className="search-icon" />
      <input ref={input} className="search-input" aria-label={label} placeholder={placeholder}
        value={value} onChange={(event) => onChange(event.target.value)}
        onKeyDown={(event) => {
          if (event.key !== 'Escape' || !value || event.nativeEvent.isComposing) return
          event.preventDefault()
          onChange('')
        }} />
      {value ? (
        <IconButton type="button" label={t('common.clear')} onClick={() => {
          onChange('')
          input.current?.focus()
        }}>
          <CloseIcon size={14} />
        </IconButton>
      ) : null}
    </div>
  )
}
