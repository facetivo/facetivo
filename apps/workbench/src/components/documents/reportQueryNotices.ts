export interface AskFailure {
  code: string
  message: string
  fields: Record<string, string>
  label: string
  query: string
}

/** A report can refresh several charts independently. Only a newer request for the same label supersedes it. */
export function reportQueryNotices(notify?: (failure: AskFailure | null) => void) {
  const pending = new Map<string, symbol>()
  const failures = new Map<string, AskFailure>()
  let visible: AskFailure | null = null

  return {
    begin(key: string) {
      const request = Symbol()
      pending.set(key, request)
      return (failure: AskFailure | null) => {
        if (pending.get(key) !== request) return
        pending.delete(key)
        const previous = failures.get(key)
        failures.delete(key)
        if (failure) failures.set(key, failure)
        if (failure || (previous && previous === visible)) {
          visible = failure ?? [...failures.values()].at(-1) ?? null
          notify?.(visible)
        }
      }
    },
    close() {
      pending.clear()
      failures.clear()
    },
  }
}
