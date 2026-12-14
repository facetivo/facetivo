import { useState } from 'react'
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { workbenchApi as api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { Button, Field, Input, Modal, Select } from '@console/components/ui'
import { nextPage, useDirectoryQuery, useLoaded } from '../../paging'
import { useSpace } from '../../state/space'
import { dashboardDrafts } from '../../state/dashboardDraft'
import { dashboardDraftQueryKey, GRID, PANEL_LIMIT, parseDashboard } from '../dashboards/model/dashboard'
import { useDashboardDraft } from '../dashboards/model/useDashboardDraft'
import type { Analysis } from './analysis'

export function AnalysisDashboard({ analysis, datasetName, close, onOpen }: {
  analysis: Analysis; datasetName: string; close: () => void; onOpen: (path: string) => void
}) {
  const { t, errorText } = useI18n()
  const { homeKey } = useSpace()
  const client = useQueryClient()
  const [existing, setExisting] = useState(false)
  const [name, setName] = useState(() => t('datasets.analysisName', { name: datasetName }).slice(0, 120))
  const [search, setSearch] = useState('')
  const q = useDirectoryQuery(search)
  const [selected, setSelected] = useState('')
  const [section, setSection] = useState('')
  const selectBoard = (id: string) => {
    setSelected(id)
    setSection('')
    open.reset()
  }
  const listing = useInfiniteQuery({
    queryKey: ['dashboards', homeKey, q],
    queryFn: ({ pageParam }) => api.listDashboards({ group: homeKey, q: q || undefined, page: pageParam, pageSize: 20 }),
    initialPageParam: 1, getNextPageParam: nextPage, enabled: existing,
  })
  const boards = useLoaded(listing.data)
  const key = section ? `new:${section}` : 'new'
  const busy = Boolean(existing && selected && dashboardDrafts.getPanel(homeKey, selected, key))
  const target = useQuery({
    queryKey: ['dashboard', homeKey, selected],
    enabled: Boolean(existing && selected),
    queryFn: async () => {
      const { dashboard } = await api.dashboard(selected)
      if ((dashboard.groupId ?? '') !== homeKey) throw new Error(t('dashboards.notFound'))
      return { dashboard: parseDashboard(dashboard) }
    },
  })
  const editable = target.data?.dashboard.canEdit === true
  // An unfinished standalone panel can coexist with new panels in other groups.
  const shared = useDashboardDraft(selected, existing && editable)
  const local = dashboardDrafts.get(homeKey, selected)
  const body = local?.body ?? shared.data?.draft?.body ?? target.data?.dashboard.body
  const groups = body?.sections?.filter((one) => one.dataset === analysis.form.dataset) ?? []
  const compatible = !section || groups.some((one) => one.id === section)
  const full = (body?.panels.length ?? 0) >= PANEL_LIMIT
  const ready = editable && target.isSuccess && shared.isSuccess && !target.isFetching && !shared.isFetching && compatible && !full && !busy
  const open = useMutation({
    mutationFn: async () => {
      if (existing) {
        if (!ready) throw new Error(t('dashboards.notFound'))
        if (dashboardDrafts.getPanel(homeKey, selected, key)) throw new Error(t('datasets.analysisDraftBusy'))
        dashboardDrafts.setPanel(homeKey, selected, key, {
          form: analysis.form,
          baseVersion: local?.baseVersion ?? shared.data.draft?.baseVersion ?? target.data.dashboard.version,
          draftVersion: local ? local.draftVersion ?? 0 : shared.data.draft?.version ?? 0,
        })
        const params = section ? '?' + new URLSearchParams({ section }) : ''
        return `/dashboard/${selected}/explore${params}`
      }
      const id = Math.random().toString(36).slice(2, 10)
      const number = analysis.panel.viz.kind === 'number'
      const created = await api.createDashboardDraft({
        name: name.trim(), description: '', groupId: homeKey || null, folderId: null,
        body: { grid: GRID, panels: [{ id, x: 0, y: 0, w: number ? 3 : 6, h: number ? 4 : 7, ...analysis.panel }] },
      })
      client.setQueryData(['dashboard', homeKey, created.dashboard.id], { dashboard: parseDashboard(created.dashboard) })
      client.setQueryData(dashboardDraftQueryKey(created.dashboard.id), { draft: created.draft })
      void client.invalidateQueries({ queryKey: ['dashboards', homeKey] })
      return `/dashboard/${created.dashboard.id}/explore/${id}`
    },
  })
  return <Modal open title={t('datasets.analysisDashboard')} onClose={close} busy={open.isPending}
    footer={<>
      <Button variant="ghost" disabled={open.isPending} onClick={close}>{t('common.cancel')}</Button>
      <Button variant="primary" loading={open.isPending} disabled={existing ? !ready : !name.trim()}
        onClick={() => open.mutate(undefined, { onSuccess: onOpen })}>
        {t(existing ? 'datasets.analysisExisting' : 'dashboards.create')}
      </Button>
    </>}>
    <div className="dialog-stack">
      <Field label={t('datasets.analysisChoose')}>
        <Select disabled={open.isPending} value={existing ? 'existing' : 'new'} onChange={(event) => {
          open.reset()
          setExisting(event.target.value === 'existing')
        }}>
          <option value="new">{t('datasets.analysisNew')}</option>
          <option value="existing">{t('datasets.analysisAddExisting')}</option>
        </Select>
      </Field>
      {existing ? <>
        <Input aria-label={t('dashboards.searchLabel')} placeholder={t('dashboards.searchPlaceholder')} value={search} disabled={open.isPending}
          onChange={(event) => { setSearch(event.target.value); selectBoard('') }} />
        <Field label={t('dashboards.title')}>
          <Select disabled={open.isPending || !boards.length} value={selected} onChange={(event) => selectBoard(event.target.value)}>
            <option value="" disabled>{t(listing.isPending ? 'datasets.analysisLoading' : boards.length ? 'datasets.analysisChoose' : 'common.nothingMatches')}</option>
            {boards.map((one) => <option value={one.id} key={one.id}>{one.name}</option>)}
          </Select>
        </Field>
        {listing.hasNextPage ? <Button size="sm" loading={listing.isFetchingNextPage} onClick={() => void listing.fetchNextPage()}>{t('common.loadMore')}</Button> : null}
        {listing.isError ? <div role="alert"><span className="field-error">{errorText(listing.error)}</span>
          <Button size="sm" onClick={() => void listing.refetch()}>{t('common.retry')}</Button></div> : null}
        {selected && editable && groups.length ? <Field label={t('dashboards.section')}>
          <Select value={section} disabled={open.isPending} onChange={(event) => { setSection(event.target.value); open.reset() }}>
            <option value="">{t('dashboards.ungrouped')}</option>
            {groups.map((one) => <option key={one.id} value={one.id}>{one.title}</option>)}
          </Select>
        </Field> : null}
        {selected && (busy || full || !compatible || target.isSuccess && !editable) ? <p role="alert" className="field-error">
          {t(busy ? 'datasets.analysisDraftBusy' : full ? 'datasets.analysisFull' : 'dashboards.notFound')}
        </p> : selected && (target.isError || shared.isError) ? <div role="alert" className="field-error">
          {errorText(target.error ?? shared.error)}
          <Button size="sm" onClick={() => void (target.isError ? target : shared).refetch()}>{t('common.retry')}</Button>
        </div> : selected && !ready ? <span role="status" className="field-hint">{t('datasets.analysisLoading')}</span> : null}
      </> : <Field label={t('dashboards.name')} required>
        <Input maxLength={120} value={name} disabled={open.isPending} onChange={(event) => setName(event.target.value)} />
      </Field>}
      {open.isError ? <p className="field-error" role="alert">{errorText(open.error)}</p> : null}
    </div>
  </Modal>
}
