import { act, fireEvent, renderHook } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { expect, it } from 'vitest'
import { useThreadPosition } from './useThreadPosition'

function mount(entry: string, scope = 'reader:me', id = 'conversation', messageTop = 80) {
  const hook = renderHook((ready: boolean) => useThreadPosition(scope, id, ready), {
    initialProps: false,
    wrapper: ({ children }) => <MemoryRouter initialEntries={[{ pathname: '/chat', key: entry }]}>{children}</MemoryRouter>,
  })
  const viewport = document.createElement('div')
  Object.defineProperties(viewport, { clientHeight: { value: 300, configurable: true }, scrollHeight: { value: 1000, configurable: true } })
  viewport.getBoundingClientRect = () => new DOMRect(0, 50, 600, 300)
  for (const [index, top] of [0, messageTop, messageTop + 300].entries()) {
    const message = document.createElement('article')
    message.dataset.messageId = String(index)
    message.getBoundingClientRect = () => new DOMRect(0, 50 + top - viewport.scrollTop, 600, index ? 300 : messageTop)
    viewport.append(message)
  }
  hook.result.current.viewportRef.current = viewport
  return { ...hook, viewport, load: () => hook.rerender(true) }
}

it('restores the visible message after loading, keeping its offset when earlier messages grew', () => {
  const first = mount('reading')
  first.load()
  expect(first.result.current.autoScroll).toBe(true)
  first.viewport.scrollTop = 140
  first.unmount()

  const back = mount('reading', 'reader:me', 'conversation', 170)
  expect(back.result.current.restorePosition).toBe(true)
  expect(back.viewport.scrollTop).toBe(0)
  back.load()
  expect(back.viewport.scrollTop).toBe(230)
  expect(back.result.current.autoScroll).toBe(false)
  back.viewport.scrollTop = 700
  fireEvent.scroll(back.viewport)
  expect(back.result.current.autoScroll).toBe(true)
  back.unmount()

  expect(mount('reading').result.current.restorePosition).toBe(false)
})

it('keeps new entries, other accounts, spaces and conversations independent', () => {
  const first = mount('scoped')
  first.load()
  first.viewport.scrollTop = 200
  first.unmount()
  for (const hook of [mount('fresh'), mount('scoped', 'other:me'), mount('scoped', 'reader:team'), mount('scoped', 'reader:me', 'other')]) {
    expect(hook.result.current.restorePosition).toBe(false)
    expect(hook.result.current.autoScroll).toBe(true)
    hook.unmount()
  }
  expect(mount('scoped').result.current.restorePosition).toBe(true)
})

it.each(['anchor disappeared', 'thread fits'])('resumes automatic scrolling when the %s', (scenario) => {
  const first = mount(scenario)
  first.load()
  first.viewport.scrollTop = 140
  first.unmount()

  const back = mount(scenario)
  if (scenario === 'anchor disappeared') back.viewport.children[1].remove()
  else Object.defineProperty(back.viewport, 'scrollHeight', { value: 300 })
  back.load()
  expect(back.result.current.autoScroll).toBe(true)
})

it('stays paused while the compact artifact hides the conversation and resumes on a deliberate jump', () => {
  const thread = mount('artifact')
  thread.load()
  thread.viewport.scrollTop = 140
  fireEvent.scroll(thread.viewport)
  expect(thread.result.current.autoScroll).toBe(false)
  Object.defineProperties(thread.viewport, { clientHeight: { value: 0 }, scrollHeight: { value: 0 } })
  fireEvent.scroll(thread.viewport)
  expect(thread.result.current.autoScroll).toBe(false)
  act(() => thread.result.current.resumeFollow())
  expect(thread.result.current.autoScroll).toBe(true)
})

it('drops the oldest entry when the in-memory history is full', () => {
  for (let index = 0; index <= 50; index++) {
    const page = mount(`entry-${index}`)
    page.load()
    page.viewport.scrollTop = 80
    page.unmount()
  }
  expect(mount('entry-0').result.current.restorePosition).toBe(false)
  expect(mount('entry-1').result.current.restorePosition).toBe(true)
})
