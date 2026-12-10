import { afterEach, expect, it, vi } from 'vitest'
import { workbenchApi as api } from '@console/lib/api'
import { documentQueries } from './documentQuery'
import { reportQueryNotices } from './reportQueryNotices'

vi.mock('@console/lib/api', async (importOriginal) => ({
  ...await importOriginal<typeof import('@console/lib/api')>(),
  workbenchApi: { askStatement: vi.fn(), submitDatasetQuery: vi.fn(), datasetQuery: vi.fn(), releaseDatasetQuery: vi.fn() },
}))

const ask = vi.mocked(api.askStatement)
const submit = vi.mocked(api.submitDatasetQuery)
const poll = vi.mocked(api.datasetQuery)
const release = vi.mocked(api.releaseDatasetQuery)
const sql = 'SELECT count(*) AS orders FROM orders'
const answer = { columns: ['orders'], rows: [[12]], rowCount: 1, truncated: false, elapsedMs: 5 }

function frame(signal = new AbortController().signal, notify?: Parameters<typeof reportQueryNotices>[0]) {
  return documentQueries('group', signal, reportQueryNotices(notify))
}

afterEach(() => vi.resetAllMocks())

it('asks directly and returns the legacy answer shape', async () => {
  ask.mockResolvedValue({ ...answer, cached: true, sql })
  await expect(frame().ask(sql, 'Total', 'domain')).resolves.toEqual(answer)
  expect(ask).toHaveBeenCalledExactlyOnceWith(sql, 'group', 'domain')
  expect(submit).not.toHaveBeenCalled()
  expect(poll).not.toHaveBeenCalled()
})

it('can retry retrieval until the frame releases its query', async () => {
  const queries = frame()
  submit.mockResolvedValue({ runId: 'run' })
  await expect(queries.submit(sql, 'Total', 'domain')).resolves.toEqual({ runId: 'run' })
  expect(submit).toHaveBeenCalledExactlyOnceWith({
    sql, groupId: 'group', domainId: 'domain', maxRows: 2000, submitKey: expect.any(String),
  }, expect.any(AbortSignal))
  expect(ask).not.toHaveBeenCalled()
  expect(poll).not.toHaveBeenCalled()
  poll.mockResolvedValueOnce({ status: 'queued' }).mockResolvedValue({ status: 'succeeded', answer })
  await expect(queries.poll('run')).resolves.toEqual({ status: 'queued' })
  await expect(queries.poll('run')).resolves.toEqual({ status: 'succeeded', answer })
  await expect(queries.poll('run')).resolves.toEqual({ status: 'succeeded', answer })
  await expect(frame().poll('run')).rejects.toMatchObject({ code: 'not_found' })
  await frame().release('run')
  expect(release).not.toHaveBeenCalled()
  release.mockResolvedValue(undefined)
  await queries.release('run')
  await queries.release('run')
  expect(release).toHaveBeenCalledExactlyOnceWith('run', expect.any(AbortSignal))
  await expect(queries.poll('run')).rejects.toMatchObject({ code: 'not_found' })
  expect(poll).toHaveBeenCalledTimes(3)
})

it('returns terminal errors and preserves field details in document notices', async () => {
  const notify = vi.fn()
  const queries = frame(undefined, notify)
  const error = { code: 'validation_failed', message: 'Check the SQL.', fields: { sql: 'Choose a dataset.' } }
  submit.mockResolvedValue({ runId: 'run' })
  await queries.submit(sql, 'Total', 'domain')
  poll.mockResolvedValueOnce({ status: 'failed', error })
  await expect(queries.poll('run')).resolves.toEqual({ status: 'failed', error })
  expect(notify).toHaveBeenCalledWith(expect.objectContaining({ ...error, label: 'Total' }))
})

it('reuses the submission key after a transient failure', async () => {
  submit.mockRejectedValueOnce(new TypeError('Connection lost')).mockResolvedValueOnce({ runId: 'run' })
  await expect(frame().submit(sql, 'Total', 'domain')).resolves.toEqual({ runId: 'run' })
  expect(submit).toHaveBeenCalledTimes(2)
  expect(submit.mock.calls[0][0].submitKey).toBe(submit.mock.calls[1][0].submitKey)
})

it('aborts a pending status request when its frame closes', async () => {
  const controller = new AbortController()
  const queries = frame(controller.signal)
  submit.mockResolvedValue({ runId: 'run' })
  await queries.submit(sql, 'Total', 'domain')
  poll.mockImplementation((_id, signal) => new Promise((_resolve, reject) => {
    signal.addEventListener('abort', () => reject(signal.reason), { once: true })
  }))
  const request = expect(queries.poll('run')).rejects.toMatchObject({ name: 'AbortError' })
  controller.abort()
  await request
})
