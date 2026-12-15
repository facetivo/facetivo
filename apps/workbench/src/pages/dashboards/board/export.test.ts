import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { groupImageSummary, waitForBoard } from './export'

describe('dashboard image readiness', () => {
  let flow: HTMLElement
  beforeEach(() => {
    vi.useFakeTimers()
    flow = document.createElement('div')
    document.body.append(flow)
  })
  afterEach(() => {
    flow.remove()
    vi.useRealTimers()
  })

  it('keeps named conditions on their own, alongside reader filters and after a reset', () => {
    flow.innerHTML = `
      <span class="wb-group-condition" title="Internal tooltip">Group · Paid</span>
      <span class="wb-group-condition">Group · Shipped</span>
      <button class="wb-group-filter-value" aria-label="Channel · All">Channel</button>
      <button class="wb-group-filter-edit">Edit</button>`
    const fixed = 'Group · Paid   /   Group · Shipped'
    expect(groupImageSummary(flow)).toBe(fixed)
    const button = flow.querySelector('button')!
    button.dataset.active = 'true'
    button.textContent = '2 excluded'
    button.setAttribute('aria-label', 'Channel · Exclude East, West')
    expect(groupImageSummary(flow)).toBe(fixed + '   /   Channel · Exclude East, West')
    delete button.dataset.active
    expect(groupImageSummary(flow)).toBe(fixed)
    flow.innerHTML = '<button class="wb-group-filter-value">All</button>'
    expect(groupImageSummary(flow)).toBe('')
  })

  it('waits for a refresh, lazy chart and actual drawing before hiding the tooltip', async () => {
    flow.innerHTML = '<figure data-reading></figure>'
    const beforeCapture = vi.fn()
    flow.addEventListener('wb:capture', beforeCapture)
    const result = waitForBoard(flow)
    await vi.advanceTimersByTimeAsync(300)
    flow.innerHTML = '<div class="wb-chart-canvas"><canvas></canvas></div>'
    await vi.advanceTimersByTimeAsync(300)
    expect(beforeCapture).not.toHaveBeenCalled()
    flow.firstElementChild?.setAttribute('data-drawn', '')
    await vi.advanceTimersByTimeAsync(300)
    expect(await result).toBe('ready')
    expect(beforeCapture).toHaveBeenCalledOnce()
  })

  it.each(['<figure data-reading></figure>', '<div class="wb-chart-canvas" data-drawn></div>'])(
    'aborts a stuck board with %s', async (markup) => {
      flow.innerHTML = markup
      const result = waitForBoard(flow)
      await vi.advanceTimersByTimeAsync(16_000)
      expect(await result).toBe('timeout')
    },
  )

  it('stops if the user navigates away while a panel is loading', async () => {
    flow.innerHTML = '<figure data-reading></figure>'
    const result = waitForBoard(flow)
    flow.remove()
    await vi.advanceTimersByTimeAsync(200)
    expect(await result).toBe('detached')
  })

  it('does not draw a raw query error in the shared image', async () => {
    flow.innerHTML = '<p class="wb-chart-bad">Query failed</p>'
    const result = waitForBoard(flow)
    await vi.advanceTimersByTimeAsync(100)
    expect(await result).toBe('failed')
  })

  it('accepts an intentionally hidden series', async () => {
    flow.innerHTML = '<div class="wb-chart-canvas"><div class="wb-chart-legend-empty"></div></div>'
    const result = waitForBoard(flow)
    await vi.advanceTimersByTimeAsync(100)
    expect(await result).toBe('ready')
  })
})
