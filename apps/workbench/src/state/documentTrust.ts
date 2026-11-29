import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { workbenchApi as api } from '@console/lib/api'

// Which documents run as written without asking.
//
// A setting, not a corner of one browser: the server keeps one answer per person per principal, so
// it is the same on every device they sign in from, and "I trust what this person sends me" is
// something they can find again rather than a flag only one machine knows about.
//
// Three principals, from narrowest to widest: one document as it is now, the writer of it, and the
// place it lives in.
export type TrustType = 'document' | 'user' | 'group'

export interface Trust {
  type: TrustType
  id: string
  /** Set for a document: the body it was trusted at. A document that changed is a new question. */
  bodySha256?: string
}

export function useDocumentTrust(userID: string | undefined) {
  const client = useQueryClient()
  const key = ['document-trust', userID] as const
  const query = useQuery({
    queryKey: key,
    queryFn: () => api.documentTrusts(),
    enabled: Boolean(userID),
    // The answer changes only when this person changes it, so it is not polled; the mutation below
    // keeps the cache honest instead.
    staleTime: 5 * 60_000,
  })
  const trusts = query.data?.items ?? []
  const find = (type: TrustType, id: string | null | undefined) =>
    id ? trusts.find((one) => one.type === type && one.id === id) : undefined
  const mutation = useMutation({
    mutationFn: (input: Trust & { trusted: boolean; account: string | undefined }) =>
      api.setDocumentTrust(input.type, input.id, input.trusted),
    onSuccess: (_, input) => {
      const changedKey = ['document-trust', input.account] as const
      if (!input.trusted) {
        client.setQueryData<{ items: Trust[] }>(changedKey, (held) => held && ({
          items: held.items.filter((one) => one.type !== input.type || one.id !== input.id),
        }))
      }
      return client.invalidateQueries({ queryKey: changedKey })
    },
  })
  return {
    trusts,
    /** This exact text of this document may run. */
    trustsDocument: (id: string | null | undefined, digest: string) => {
      const held = find('document', id)
      return Boolean(held && digest !== '' && held.bodySha256 === digest)
    },
    /** Documents written by this person run wherever they live. */
    trustsWriter: (writerID: string | null | undefined) => Boolean(find('user', writerID)),
    /** Documents in this space run, whosever they are. */
    trustsSpace: (groupID: string | null | undefined) => Boolean(find('group', groupID)),
    /** Whether this person has vouched for their own documents — the personal space's setting. */
    trustsSelf: () => Boolean(find('user', userID)),
    setTrust: (type: TrustType, id: string, trusted: boolean) =>
      mutation.mutate({ type, id, trusted, account: userID }),
    setTrustAsync: (type: TrustType, id: string, trusted: boolean) =>
      mutation.mutateAsync({ type, id, trusted, account: userID }),
    hasTrust: (type: TrustType, id: string | null | undefined) => Boolean(find(type, id)),
    error: mutation.error ?? query.error,
    retry: () => query.refetch(),
    loading: query.isPending,
    pending: mutation.isPending,
  }
}
