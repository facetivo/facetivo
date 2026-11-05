import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@console/lib/api'
import type { Preset } from '@console/types'

// `/key` installs, `/-key` takes back. Anything else — including a `/` that starts a sentence — is a
// message, so the pattern is anchored rather than a prefix test: a slash command is the whole line.
const INSTALL = /^\/([a-z0-9][a-z0-9_-]{0,59})$/
const DROP = /^\/-([a-z0-9][a-z0-9_-]{0,59})$/

/** How many keys a typed line is resolved against: the whole library, at the largest page there is. */
const PRESET_LOOKUP = 200

export interface CommandResult {
  ok: boolean
  key: string
  title: string
  message: string
  /** What the line asks for: a preset to install, or one to take back. */
  action: 'install' | 'drop'
}

// usePresets is the composer's side of the assembly: what may be installed, what this thread has
// installed, and the one line that changes it.
//
// The command is answered here rather than in the page because the page has no opinion about
// presets — it asks this hook whether the line it was handed was a command, and a null answer means
// "send it".
export function usePresets(conversationID: string | null) {
  const queryClient = useQueryClient()

  // Every key the reader may install, across every space: a line is `/colours` wherever it was
  // written, and the server decides which home wins. One page, read rather than scrolled — the
  // lookup is a key, not a browse.
  const available = useQuery({
    queryKey: ['presets', 'installed-from'],
    queryFn: () => api.listPresets({ pageSize: PRESET_LOOKUP }),
    staleTime: 30_000,
  })

  const assemblyKey = ['presets', 'installed', conversationID]
  const installed = useQuery({
    queryKey: assemblyKey,
    queryFn: () => api.conversationPresets(conversationID as string),
    enabled: Boolean(conversationID),
  })

  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: assemblyKey })
  }

  const install = useMutation({
    mutationFn: (key: string) => api.installPreset(conversationID as string, key),
    onSuccess: refresh,
  })
  const drop = useMutation({
    mutationFn: (key: string) => api.dropPreset(conversationID as string, key),
    onSuccess: refresh,
  })

  const run = async (line: string): Promise<CommandResult | null> => {
    const text = line.trim()
    const taking = DROP.exec(text)
    const giving = INSTALL.exec(text)
    if (!taking && !giving) return null

    const key = (taking ?? giving)![1]
    const preset: Preset | undefined = available.data?.items.find((one) => one.key === key)
    if (!preset) {
      return { ok: false, key, title: key, message: 'unknown', action: taking ? 'drop' : 'install' }
    }
    // A line is a line: nothing happens until the message it is part of is sent. Typing a command is
    // not consent to run it — the composer is where a line is staged, and sending is what commits it.
    return {
      ok: true, key, title: preset.title, message: 'deferred',
      action: taking ? 'drop' : 'install',
    }
  }

  // apply is the commit half: run what a staged line asked for, once there is a thread to run it in.
  const apply = async (action: 'install' | 'drop', key: string): Promise<void> => {
    if (!conversationID) return
    if (action === 'drop') await drop.mutateAsync(key)
    else await install.mutateAsync(key)
  }

  return {
    available: available.data?.items ?? [],
    installed: installed.data?.installed ?? [],
    assembly: installed.data?.assembly ?? {},
    busy: install.isPending || drop.isPending,
    run,
    apply,
  }
}
