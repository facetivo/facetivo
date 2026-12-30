import { useEffect, useState } from 'react'
import type { Agent, Conversation, ReasoningEffort } from '@console/types'
import type { ModelChoice } from '../composer/ChatControls'

type ModelSettings = {
  providerId: string
  modelId: string
  contextWindow: number
  reasoningEffort: ReasoningEffort
}
type Target = { agent?: Pick<Agent, 'id' | 'version'>; model?: ModelSettings }

function readTarget(key: string): Target {
  try {
    const saved = JSON.parse(sessionStorage.getItem(key) ?? '{}') as Target
    const { agent, model } = saved
    if (agent && (typeof agent.id !== 'string' || !Number.isInteger(agent.version))) return {}
    if (model && (typeof model.providerId !== 'string' || typeof model.modelId !== 'string' ||
      typeof model.contextWindow !== 'number' || typeof model.reasoningEffort !== 'string')) return {}
    return { agent, model }
  } catch { return {} }
}

// The page remounts for each account, space and conversation. Only a new unsent
// draft needs local settings. Resolve identifiers against the current pickers.
export function useDraftTarget(key: string | null, hasDraft: boolean, agents: Agent[], choices: ModelChoice[], previous?: Conversation) {
  const [target, setTarget] = useState<Target>(() => key && hasDraft ? readTarget(key) : {})
  const { agent, model } = target
  useEffect(() => {
    if (!key || model || !choices.length) return
    const choice = choices.find((one) => one.providerId === previous?.providerId && one.model.id === previous?.modelId) ?? choices[0]
    setTarget((last) => last.model ? last : { ...last, model: {
      providerId: choice.providerId, modelId: choice.model.id,
      contextWindow: choice.model.contextWindows.at(-1)?.value ?? 0, reasoningEffort: choice.model.reasoningEfforts[0] ?? '',
    } })
  }, [key, model, choices, previous])
  useEffect(() => {
    if (!key) return
    try {
      if (hasDraft && (agent || model)) sessionStorage.setItem(key, JSON.stringify(target))
      else sessionStorage.removeItem(key)
    } catch { /* The composer also works when tab storage is unavailable. */ }
  }, [key, hasDraft, agent, model, target])

  // An unavailable agent must not silently hand the draft to a default model.
  const pickedAgent = agent ? agents.find((one) => one.id === agent.id && one.version === agent.version) ?? null : null
  const current = !agent && model ? choices.find((one) => {
    if (one.providerId !== model.providerId || one.model.id !== model.modelId) return false
    const { contextWindows, reasoningEfforts } = one.model
    return (contextWindows.length ? contextWindows.some((item) => item.value === model.contextWindow) : model.contextWindow === 0) &&
      (reasoningEfforts.length ? reasoningEfforts.includes(model.reasoningEffort) : model.reasoningEffort === '')
  }) ?? null : null
  return {
    pickedAgent, current,
    draftContext: model?.contextWindow ?? 0, draftEffort: model?.reasoningEffort ?? '',
    missing: agent ? !pickedAgent && 'agent' : model && !current && 'model',
    setPickedAgent: (next: Agent | null) => setTarget((last) => ({
      ...last, agent: next ? { id: next.id, version: next.version } : undefined,
    })),
    pickModel: (choice: ModelChoice, contextWindow: number, reasoningEffort: ReasoningEffort) => setTarget({
      model: { providerId: choice.providerId, modelId: choice.model.id, contextWindow, reasoningEffort },
    }),
  }
}
