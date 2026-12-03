import { expect, it, vi } from 'vitest'
import { reportQueryNotices, type AskFailure } from './reportQueryNotices'

function refusal(label: string): AskFailure {
  return { label, code: 'query_failed', message: 'Unavailable', fields: {}, query: '' }
}

it('preserves each chart failure until that chart recovers', () => {
  const notify = vi.fn()
  const notices = reportQueryNotices(notify)
  const revenue = refusal('Revenue')
  const volume = refusal('Volume')
  notices.begin('Revenue')(revenue)
  notices.begin('Volume')(null)
  notices.begin('Volume')(volume)
  notices.begin('Volume')(null)
  notices.begin('Revenue')(null)
  expect(notify.mock.calls).toEqual([[revenue], [volume], [revenue], [null]])
})

it('ignores outdated filter responses and requests from a closed frame', () => {
  const notify = vi.fn()
  const notices = reportQueryNotices(notify)
  const stale = notices.begin('Orders')
  const latest = notices.begin('Orders')
  latest(null)
  stale(refusal('Orders'))
  const pending = notices.begin('Units')
  notices.close()
  pending(refusal('Units'))
  expect(notify).not.toHaveBeenCalled()
})
