import { useEffect, useId, useRef, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Button, Field, Input, Modal, Select, Toggle } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import type { BriefImportInput, BriefImportResult } from '@console/types'
import { briefCSVFields, buildImportRows, initialMapping, parseBriefCSV, type BriefCSVMapping, type CSV } from './briefCsv'
import { briefValidationMessage } from './briefValidation'

const maxRows = 500
const maxBytes = 8 * 1024 * 1024
const statusMessage = {
  ready: 'handbook.csvReady', duplicate: 'handbook.csvDuplicate', invalid: 'handbook.csvInvalid', imported: 'handbook.csvImported',
} as const
const fileErrorMessage = {
  'invalid': 'handbook.csvInvalidFile', 'too-many': 'handbook.csvTooLarge', 'empty': 'handbook.csvNoRows', 'size': 'handbook.csvFileTooLarge',
} as const

export function BriefImport({ home, onClose }: { home: string; onClose: () => void }) {
  const { t, errorText } = useI18n()
  const client = useQueryClient()
  const inputId = useId()
  const changeRef = useRef<HTMLInputElement>(null)
  const doneRef = useRef<HTMLParagraphElement>(null)
  const fileGeneration = useRef(0)
  const [loaded, setLoaded] = useState<CSV>()
  const [mapping, setMapping] = useState<BriefCSVMapping>(initialMapping([]))
  const [published, setPublished] = useState(true)
  const [issue, setIssue] = useState<keyof typeof fileErrorMessage>()
  const [preview, setPreview] = useState<BriefImportResult>()
  const [done, setDone] = useState(false)
  useEffect(() => { if (done) doneRef.current?.focus() }, [done])
  const importing = useMutation({
    mutationFn: (payload: BriefImportInput) => api.importBriefs(payload),
    onSuccess: (result, payload) => {
      setPreview(result)
      setDone(!payload.preview && !result.rows.some((row) => row.status === 'invalid'))
      if (!payload.preview && result.imported) void client.invalidateQueries({ queryKey: ['briefs', home] })
    },
  })
  const read = async (file?: File) => {
    const generation = ++fileGeneration.current
    setIssue(undefined)
    setPreview(undefined)
    setLoaded(undefined)
    setDone(false)
    importing.reset()
    if (!file) return
    if (file.size > maxBytes) { setIssue('size'); return }
    try {
      const csv = parseBriefCSV(await file.text())
      if (generation !== fileGeneration.current) return
      if (!csv) { setIssue('invalid'); return }
      if (!csv.headers.length || !csv.rows.length) { setIssue('empty'); return }
      if (csv.rows.length > maxRows) { setIssue('too-many'); return }
      setLoaded(csv)
      setMapping(initialMapping(csv.headers))
    } catch {
      if (generation === fileGeneration.current) setIssue('invalid')
    }
  }

  const submit = (isPreview: boolean) => {
    if (!loaded) return
    const payload = { groupId: home || undefined, preview: isPreview, rows: buildImportRows(loaded, mapping, published) }
    if (new Blob([JSON.stringify(payload)]).size > maxBytes) { setIssue('size'); return }
    setIssue(undefined)
    importing.mutate(payload)
  }
  const picked = Object.values(mapping).filter((one) => one !== '')
  const validMapping = mapping.title !== '' && mapping.body !== '' && new Set(picked).size === picked.length
  const ready = preview?.rows.filter((row) => row.status === 'ready').length ?? 0
  const validRows = !preview?.rows.some((row) => row.status === 'invalid')
  const mappingChoices = loaded?.headers ?? []
  const rows = loaded && preview ? buildImportRows(loaded, mapping, published) : []
  const footer = <>
    {preview ? <Button variant="ghost" disabled={importing.isPending} onClick={() => { setPreview(undefined); importing.reset() }}>{t('handbook.csvEditMapping')}</Button>
      : <Button variant="ghost" disabled={importing.isPending} onClick={onClose}>{t('common.cancel')}</Button>}
    <Button variant="primary" loading={importing.isPending} disabled={preview ? !validRows || !ready : !loaded || !validMapping}
      onClick={() => submit(!preview)}>
      {preview ? t('handbook.csvImportCount', { count: ready }) : t('handbook.csvPreview')}
    </Button>
  </>

  return <Modal open size="lg" title={t('handbook.importCSV')} help={t('handbook.csvGuide')}
    onClose={onClose} busy={importing.isPending} footer={done ? undefined : footer} initialFocusRef={changeRef}>
    <div className="handbook-import-body">
      {!preview ? <Field label={t(loaded ? 'handbook.csvNewFile' : 'handbook.csvFile')} htmlFor={inputId}>
        <Input id={inputId} ref={changeRef} type="file" accept=".csv,text/csv,text/plain" disabled={importing.isPending}
          onChange={(event) => void read(event.currentTarget.files?.[0])} />
      </Field> : null}
      {loaded && !preview ? <>
        <fieldset className="handbook-csv-mapping">
          <legend>{t('handbook.csvColumns')}</legend>
          {briefCSVFields.map(({ key, label, required }) => <Field key={key} label={t(label)}>
            <Select value={mapping[key]} required={required} disabled={importing.isPending}
              onChange={(event) => setMapping((current) => ({ ...current, [key]: event.target.value }))}>
              <option value="">{t(required ? 'handbook.csvSelectColumn' : 'handbook.csvIgnoreColumn')}</option>
              {mappingChoices.map((name, index) => <option key={index} value={index}
                disabled={mapping[key] !== String(index) && picked.includes(String(index))}>{name || String(index + 1)}</option>)}
            </Select>
          </Field>)}
        </fieldset>
        <div className="handbook-publish-control">
          <Toggle checked={published} disabled={importing.isPending} label={t('handbook.publish')} onChange={setPublished} />{t('handbook.publish')}
        </div>
      </> : null}
      {issue ? <p className="field-error" role="alert">{t(fileErrorMessage[issue])}</p> : null}
      {importing.isError ? <p className="field-error" role="alert">{errorText(importing.error)}</p> : null}
      {preview && loaded ? <>
        {done ? <p ref={doneRef} tabIndex={-1} role="status">{t('handbook.csvImportedCount', { count: preview.imported })}</p> : null}
        <div className="handbook-csv-results" tabIndex={0} role="region" aria-label={t('handbook.csvDetails')}>
          <table><thead><tr><th scope="col">{t('handbook.csvRow')}</th><th scope="col">{t('presets.name')}</th>
            <th scope="col">{t('handbook.csvStatus')}</th></tr></thead>
          <tbody>{preview.rows.map((row) => <tr key={row.index}>
            <td>{loaded.rows[row.index]?.line}</td><td title={rows[row.index]?.title}>{rows[row.index]?.title}</td>
            <td data-status={row.status}>{t(statusMessage[row.status])}{row.errors ? <ul>{Object.entries(row.errors).map(([key, message]) => {
              const field = briefCSVFields.find((one) => one.key === key)
              const reason = briefValidationMessage(message, t)
              return <li key={key}>{field ? `${t(field.label)} · ${reason}` : reason}</li>
            })}</ul> : null}</td>
          </tr>)}</tbody></table>
        </div>
      </> : null}
    </div>
  </Modal>
}
