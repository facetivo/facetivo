import { useEffect, useRef, useState } from 'react'
import { CheckIcon, CopyIcon } from '@console/components/icons'
import { IconButton } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import type { DatasetFieldNode } from './fieldMetadata'

export function DatasetFieldReference({ value, label }: { value: string; label: string }) {
  const { t } = useI18n()
  const [copied, setCopied] = useState(false)
  const mounted = useRef(false)
  const timer = useRef(0)
  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
      window.clearTimeout(timer.current)
    }
  }, [])
  return <IconButton type="button" label={copied ? t('shared.copied') : label} onClick={async () => {
    try {
      await navigator.clipboard.writeText(value)
    } catch {
      return
    }
    if (!mounted.current) return
    setCopied(true)
    window.clearTimeout(timer.current)
    timer.current = window.setTimeout(() => setCopied(false), 1500)
  }}>{copied ? <CheckIcon size={13} /> : <CopyIcon size={13} />}</IconButton>
}

export function FieldPathCopy({ node }: { node: DatasetFieldNode }) {
  const { t } = useI18n()
  const value = node.sql ?? node.path
  return <DatasetFieldReference value={value} label={t(node.sql ? 'datasets.content.copyField' : 'datasets.copySchemaPath', { name: node.path })} />
}
