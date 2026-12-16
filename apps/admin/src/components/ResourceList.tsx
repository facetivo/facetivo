import { useRef, type RefObject } from 'react'
import { CloseIcon, SearchIcon } from '@console/components/icons'
import { IconButton } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import './resource-list.css'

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
    <div className="search-box admin-resource-search">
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

interface Resource {
  name: string
  slug?: string
}

export function ResourceIdentity({ name, slug }: Resource) {
  return (
    <span className="admin-resource-identity">
      <span className="access-row-name admin-resource-name">{name}</span>
      {slug && slug !== name ? <span className="admin-resource-slug">{slug}</span> : null}
    </span>
  )
}
