import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it } from 'vitest'
import { I18nProvider } from '@console/i18n'
import type { ChatContext } from '@console/types'
import ContextRing from './ContextRing'

const initial: ChatContext = {
  window: 10000,
  used: 2500,
  estimated: true,
  measured: false,
  system: 1000,
  tools: 250,
  conversation: 100,
  toolCalls: 100,
  toolResults: 1050,
}

const ring = (context: ChatContext) => (
  <I18nProvider>
    <ContextRing context={context} />
  </I18nProvider>
)

beforeEach(() => localStorage.setItem('facetivo.locale', 'zh'))
afterEach(() => {
  cleanup()
  localStorage.removeItem('facetivo.locale')
})

it('shows the initial projection, hides empty parts and separates last actual input', async () => {
  const view = render(ring(initial))
  const button = screen.getByRole('button', { name: '预计上下文占用 25.0%' })
  fireEvent.focus(button)
  const details = await screen.findByRole('tooltip')
  expect(details).toHaveTextContent('2,500 / 10,000')
  expect(details).toHaveTextContent('工具结果1,050 10.5%')
  expect(details).not.toHaveTextContent('推理内容')
  expect(details).not.toHaveTextContent('上次实际输入')
  view.rerender(ring({ ...initial, used: 2700, lastPrompt: 1590, measured: true, reasoning: 100, attachments: 100 }))
  expect(details).toHaveTextContent('上次实际输入1,590 tokens')
  expect(details).toHaveTextContent('推理内容')
  expect(details).toHaveTextContent('图片')
  fireEvent.keyDown(button, { key: 'Escape' })
  expect(screen.queryByRole('tooltip')).toBeNull()
})

it('supports old events and shows overflow without overfilling the arcs', () => {
  const view = render(ring({ ...initial, estimated: false }))
  expect(screen.queryByRole('button')).toBeNull()
  view.rerender(ring({ ...initial, estimated: false, measured: true }))
  expect(screen.getByRole('button')).toHaveAccessibleName('上下文已用 25.0%')
  view.rerender(ring({ ...initial, window: 2000 }))
  expect(screen.getByRole('button')).toHaveAccessibleName('预计上下文占用 125.0%')
  const lengths = Array.from(view.container.querySelectorAll('.wb-ring-fill'), (arc) =>
    Number.parseFloat(arc.getAttribute('stroke-dasharray') ?? '0'),
  )
  expect(lengths.reduce((total, n) => total + n, 0)).toBeCloseTo(15.5 * Math.PI)
  view.rerender(ring({ ...initial, window: 0 }))
  expect(screen.queryByRole('button')).toBeNull()
})
