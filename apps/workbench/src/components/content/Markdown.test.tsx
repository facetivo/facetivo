import { render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'
const chart = vi.hoisted(() => ({ render: vi.fn(() => null), parse: vi.fn(() => ({ ok: true, spec: {} })) }))
vi.mock('../../chart-spec', () => ({ ChartBlock: chart.render, parseChartSpec: chart.parse }))
import Markdown from './Markdown'
afterEach(() => vi.unstubAllGlobals())

it('public shares display quoted chart fences as code without executing chart requests', () => {
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  render(<I18nProvider><Markdown charts={false} text={'Plain description\n\n> ```chart\n> {"dataset":"private"}\n> ```'} /></I18nProvider>)
  expect(screen.getByText('Plain description')).toBeVisible()
  expect(screen.getByText(/"dataset"/)).toBeVisible()
  expect(chart.render).not.toHaveBeenCalled()
  expect(chart.parse).not.toHaveBeenCalled()
})
