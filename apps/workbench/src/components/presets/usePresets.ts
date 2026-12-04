import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, workbenchApi as api } from '@console/lib/api'
import type { Preset, PresetKind } from '@console/types'

// `/key` installs, `/-key` takes back. Anything else — including a `/` that starts a sentence — is a
// message, so the pattern is anchored rather than a prefix test: a slash command is the whole line.
const INSTALL = /^\/([a-z0-9][a-z0-9._-]{0,59})$/
const DROP = /^\/-([a-z0-9][a-z0-9._-]{0,59})$/

export const isPresetCommand = (text: string) => INSTALL.test(text) || DROP.test(text)

// Page size for command suggestions; exact command resolution uses the current home's by-key endpoint.
const PRESET_LOOKUP = 100

export type CommandResult = {
  key: string
  title: string
  message: string
  /** What the line asks for: a preset to install, or one to take back. */
  action: 'install' | 'drop'
} & ({ ok: true; kind: PresetKind } | { ok: false })

// usePresets is the composer's side of the assembly: what may be installed, what this thread has
// installed, and the one line that changes it.
//
// The command is answered here rather than in the page because the page has no opinion about
// presets — it asks this hook whether the line it was handed was a command, and a null answer means
// "send it".
export function usePresets(conversationID: string | null, home: string, scope: string, agentId?: string) {
  const queryClient = useQueryClient()

  const available = useQuery({
    queryKey: ['presets', 'installed-from', home, scope],
    queryFn: async () => {
      const first = await api.listPresets({ home, pageSize: PRESET_LOOKUP })
      const items = [...first.items]
      for (let page = 2; items.length < first.total; page++) {
        const next = await api.listPresets({ home, pageSize: PRESET_LOOKUP, page })
        if (!next.items.length) break
        items.push(...next.items)
      }
      return { ...first, items }
    },
    staleTime: 30_000,
  })

  const assemblyKey = ['presets', 'installed', conversationID, scope]
  const installed = useQuery({
    queryKey: assemblyKey,
    queryFn: () => api.conversationPresets(conversationID as string),
    enabled: Boolean(conversationID),
  })
  const preview = useQuery({
    queryKey: ['handbook-defaults', 'effective', home, agentId, scope],
    queryFn: () => api.effectiveHandbookDefaults(home, agentId),
    enabled: !conversationID && Boolean(home || agentId),
  })
  const choices = available.data?.items ?? []
  const defaults = conversationID ? installed.data?.defaults : preview.data?.effective
  const defaultBriefs = conversationID ? installed.data?.defaultBriefs ?? [] : preview.data?.briefs ?? []
  const active = installed.data?.installed ?? (defaults
    ? [defaults.playbookId, ...defaults.guidelineIds].flatMap((id) => choices.find((one) => one.id === id) ?? []) : [])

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
    let preset: Preset | undefined = taking ? active.find((one) => one.key === key) : undefined
    if (!preset) {
      try { preset = (await api.namedPreset(key, home)).preset }
      catch (error) { if (!(error instanceof ApiError && error.status === 404)) throw error }
    }
    if (!preset || (!taking && !preset.enabled)) {
      return { ok: false, key, title: key, message: 'unknown', action: taking ? 'drop' : 'install' }
    }
    // A line is a line: nothing happens until the message it is part of is sent. Typing a command is
    // not consent to run it — the composer is where a line is staged, and sending is what commits it.
    return {
      ok: true, key, title: preset.title, kind: preset.kind, message: 'deferred',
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
    available: choices,
    installed: active,
    defaults,
    defaultBriefs,
    assembly: installed.data?.assembly ?? {},
    busy: install.isPending || drop.isPending,
    run,
    apply,
  }
}
