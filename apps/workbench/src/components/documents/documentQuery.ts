import { ApiError, workbenchApi as api } from '@console/lib/api'
import type { SQLRunError } from '@console/types'
import { FRAME_RPC_TIMEOUT, type FrameHandlers } from './frameBridge'
import type { reportQueryNotices } from './reportQueryNotices'

function failureOf(error: unknown): SQLRunError {
  const problem = error as Partial<SQLRunError>
  return { code: problem?.code ?? 'failed', message: problem?.message ?? String(error), fields: problem?.fields }
}

export function documentQueries(groupId: string, frameSignal: AbortSignal,
  notices: ReturnType<typeof reportQueryNotices>): Pick<FrameHandlers, 'ask' | 'submit' | 'poll' | 'release'> {
  const runs = new Map<string, (failure: SQLRunError | null) => void>()
  const rpcSignal = () => AbortSignal.any([frameSignal, AbortSignal.timeout(FRAME_RPC_TIMEOUT)])

  const begin = (sql: string, label: string, domainId: string) => {
    const query = JSON.stringify({ sql, ...(domainId ? { domainId } : {}) })
    const settle = notices.begin(label ? 'label:' + label : JSON.stringify([domainId, sql]))
    return (failure: SQLRunError | null) => settle(failure && {
      ...failure, fields: failure.fields ?? {}, label,
      query: query.length > 600 ? query.slice(0, 600) + '…' : query,
    })
  }

  return {
    async ask(sql, label, domainId) {
      const settle = begin(sql, label, domainId)
      try {
        const { columns, rows, rowCount, truncated, elapsedMs } = await api.askStatement(sql, groupId, domainId)
        settle(null)
        return { columns, rows, rowCount, truncated, elapsedMs }
      } catch (error) {
        settle(failureOf(error))
        throw error
      }
    },

    async submit(sql, label, domainId) {
      const settle = begin(sql, label, domainId)
      const signal = rpcSignal()
      try {
        const input = { sql, groupId, domainId, maxRows: 2000, submitKey: crypto.randomUUID() }
        const submit = () => api.submitDatasetQuery(input, signal)
        const result = await submit().catch((error: unknown) => {
          const transient = error instanceof TypeError || (error instanceof ApiError && error.status >= 500)
          if (!transient || signal.aborted) throw error
          return submit()
        })
        runs.set(result.runId, settle)
        return result
      } catch (error) {
        settle(failureOf(error))
        throw error
      }
    },

    async poll(runId) {
      const settle = runs.get(runId)
      if (!settle) throw new ApiError(404, { code: 'not_found', message: 'This frame did not submit that query.' })
      try {
        const result = await api.datasetQuery(runId, rpcSignal())
        if (result.error || result.status === 'succeeded') settle(result.error ?? null)
        return result
      } catch (error) {
        if (error instanceof ApiError && error.status < 500) settle(failureOf(error))
        throw error
      }
    },

    async release(runId) {
      if (!runs.has(runId)) return
      await api.releaseDatasetQuery(runId, rpcSignal())
      runs.get(runId)?.(null)
      runs.delete(runId)
    },
  }
}
