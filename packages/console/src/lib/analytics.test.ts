import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { catalogs } from '../i18n/locales'
import { actions, pages } from './analyticsCatalog'
import { describePage, installPageTracking, pageChanged, press } from './analytics'

const id = 'ec0cb5e7-964a-4ac6-be52-5c22cadc7663'

it('recognises the distinct Workbench pages without collecting route values', () => {
  expect(describePage('/s/team/datasets')).toEqual({ entity: 'dataset_list', entityId: '' })
  expect(describePage('/s/team/datasets/sql', '?dataset=store')).toEqual({ entity: 'dataset_sql', entityId: '' })
  expect(describePage('/s/me/datasets/' + id)).toEqual({ entity: 'dataset', entityId: id })
  expect(describePage('/s/team/dashboard/' + id, '?dashboardMode=preview&q=abc').entity).toBe('dashboard_preview')
  expect(describePage('/s/team/dashboard/' + id, '?dashboardMode=edit').entity).toBe('dashboard_edit')
  expect(describePage('/s/me/dashboard/' + id + '/explore/secret').entity).toBe('panel_editor')
  expect(describePage('/s/me/dashboard/' + id + '/explore/prometheus').entity).toBe('prometheus_editor')
  expect(describePage('/s/team/doc/' + id, '?edit=1').entity).toBe('document_edit')
  expect(describePage('/s/me/doc/private-title')).toEqual({ entity: 'document', entityId: '' })
  expect(describePage('/s/me/integrations/runs/' + id)).toEqual({ entity: 'integration_run', entityId: id })
  expect(describePage('/s/me/integrations/triggers').entity).toBe('trigger')
  expect(describePage('/s/me/private-title?text=abc')).toEqual({ entity: 'other', entityId: '' })
})

it('gives each page and action a distinct key and localised step label', () => {
  const all = [...pages, ...actions]
  expect(new Set(all).size).toBe(all.length)
  for (const locale of Object.values(catalogs)) {
    for (const key of all) expect(locale.messages[`journey.step.${key}`]).toBeTruthy()
  }
})

type Entry = {
  name: string
  entity: string
  sessionId: string
  props: { visibleMs?: number; target?: string; capped?: boolean; viewId: string }
}

describe('authenticated visit', () => {
  let stop: () => void
  let entries: Entry[]
  let visits: number
  let hidden: boolean
  const tick = async (ms = 0) => vi.advanceTimersByTimeAsync(ms)
  const visibility = (away: boolean) => {
    hidden = away
    document.dispatchEvent(new Event('visibilitychange'))
  }
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['Date', 'performance', 'setInterval', 'clearInterval'] })
    hidden = false
    vi.spyOn(document, 'hidden', 'get').mockImplementation(() => hidden)
    visits = 0
    entries = []
    vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
      if (url.endsWith('/analytics/session')) return Response.json({ sessionId: 'session' + ++visits })
      expect(url).toBe('/api/workbench/events')
      entries.push(...JSON.parse(String(options.body)).events)
      return Response.json({ stored: 1 })
    }))
    stop = installPageTracking('reader')
  })
  afterEach(async () => {
    stop()
    await tick()
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('deduplicates effect replay and filter edits, but tracks a new mode or workspace', async () => {
    const url = '/s/me/dashboard/' + id
    pageChanged(url, '?q=secret')
    stop()
    stop = installPageTracking('reader')
    pageChanged(url)
    await tick(1500)
    pageChanged(url, '?f.user=secret')
    press('dashboard.filter.apply')
    pageChanged(url, '?dashboardMode=edit')
    await tick(500)
    pageChanged('/s/team/dashboard/' + id, '?dashboardMode=edit')
    await tick()
    expect(entries.map(e => e.name)).toEqual(['page.view', 'ui.click', 'page.leave', 'page.view', 'page.leave', 'page.view'])
    expect(entries[1].props.target).toBe('dashboard.filter.apply')
    expect(entries[2].props).toMatchObject({ visibleMs: 1500, viewId: entries[0].props.viewId })
    expect(entries[4].props.visibleMs).toBe(500)
    expect(entries[3].entity).toBe('dashboard_edit')
    expect(JSON.stringify(entries)).not.toMatch(/secret|team|reader|dashboardMode/)
    expect(visits).toBe(1)
  })

  it('checkpoints visible time, pauses while hidden and splits a long absence', async () => {
    pageChanged('/s/me/datasets')
    await tick(30_100)
    visibility(true)
    press('sql.run')
    await tick(15_000)
    visibility(false)
    await tick(2000)
    visibility(true)
    await tick(30 * 60_000)
    visibility(false)
    await tick()
    expect(entries.map(e => e.name)).toEqual(['page.view', 'page.stay', 'page.stay', 'page.stay', 'page.leave', 'page.view'])
    expect(entries.map(e => e.props.visibleMs)).toEqual([undefined, 30_000, 30_100, 32_100, 32_100, undefined])
    expect(entries[0].sessionId).not.toBe(entries[5].sessionId)
    expect(JSON.parse(sessionStorage.getItem('facetivo.visit')!).id).toBe(entries[5].sessionId)
  })

  it('skips invisible pages and emits a single leave on repeated pagehide', async () => {
    visibility(true)
    pageChanged('/s/me/agents')
    pageChanged('/s/me/datasets/sql', '?q=test')
    await tick(4100)
    expect(entries).toEqual([])
    visibility(false)
    await tick(700)
    press('sql.run')
    window.dispatchEvent(new Event('pagehide'))
    window.dispatchEvent(new Event('pagehide'))
    await tick()
    expect(entries.map(e => e.name)).toEqual(['page.view', 'ui.click', 'page.leave'])
    expect(entries.at(-1)?.props.visibleMs).toBe(700)
    expect(entries.every(e => e.entity === 'dataset_sql')).toBe(true)
    window.dispatchEvent(new Event('pageshow'))
    await tick()
    expect(entries.at(-1)?.name).toBe('page.view')
    expect(visits).toBe(1)
  })

  it('never reuses a visit after switching accounts', async () => {
    pageChanged('/s/me')
    await tick(800)
    stop()
    stop = installPageTracking('next-reader')
    pageChanged('/s/me')
    await tick(800)
    expect(visits).toBe(2)
    expect(entries.map(e => e.sessionId)).toEqual(['session1', 'session2'])
    expect(JSON.parse(sessionStorage.getItem('facetivo.visit')!).actor).toBe('next-reader')
  })

  function delayFirstBatch() {
    let release!: () => void
    vi.mocked(fetch).mockImplementationOnce(() => new Promise<Response>(resolve => {
      release = () => resolve(Response.json({ stored: 1 }))
    }))
    return () => release()
  }

  it('preserves step order when a page change and tab hide race a slow first batch', async () => {
    const release = delayFirstBatch()
    pageChanged('/s/me/datasets')
    await tick(400)
    press('dataset.analysis')
    pageChanged('/s/me/datasets/sql')
    await tick(400)
    press('sql.run')
    visibility(true)
    await tick()
    expect(fetch).toHaveBeenCalledTimes(2)
    expect(entries).toEqual([])
    release()
    await tick()
    expect(entries.map(e => e.props.target ?? e.name)).toEqual([
      'dataset.analysis', 'page.leave', 'page.view', 'sql.run', 'page.stay',
    ])
    expect(entries[1].props.visibleMs).toBe(400)
    expect(entries[4].props.visibleMs).toBe(400)
    expect(entries[1].props.viewId).not.toBe(entries[2].props.viewId)
  })

  it('drops queued actions from another account when the previous request finishes late', async () => {
    const release = delayFirstBatch()
    pageChanged('/s/me/datasets')
    await tick(400)
    press('dataset.analysis')
    stop()
    stop = installPageTracking('next-reader')
    pageChanged('/s/me')
    await tick()
    release()
    await tick()
    expect(entries.map(e => e.sessionId)).toEqual(['session2'])
    expect(JSON.parse(sessionStorage.getItem('facetivo.visit')!)).toMatchObject({ actor: 'next-reader', id: 'session2' })
  })

  it('caps cumulative visible time per page and does not keep sending heartbeats', async () => {
    pageChanged('/s/me/doc/' + id)
    await tick(32 * 60_000)
    window.dispatchEvent(new Event('pagehide'))
    await tick()
    expect(entries.filter(e => e.name === 'page.stay')).toHaveLength(60)
    expect(entries.at(-1)?.props).toMatchObject({ capped: true, visibleMs: 1_800_000 })
  })
})
