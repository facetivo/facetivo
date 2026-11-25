import { useEffect, useRef, useState, type RefObject } from 'react'
import { ComposerPrimitive } from '@assistant-ui/react'
import RichComposer, { type RichComposerHandle } from './RichComposer'
import ImageLightbox from './ImageLightbox'
import { CloseIcon, SendIcon, StopIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import type { Agent, ChatContext, PendingQuestion, Preset, ReasoningEffort } from '@console/types'
import ContextRing from './ContextRing'
import MemoryMenu from './MemoryMenu'
import { PresetCommands } from './presets/PresetCommands'
import { AgentPicker, ModelPicker, type ModelChoice } from '../pages/chat/ChatControls'

export interface StagedPreset {
  action: 'install' | 'drop'
  key: string
  title: string
}

// The composer is the one control the page keeps mounted through every state — parked question,
// running turn, empty draft — so it owns its own editing state and only reports the text and the
// actions upward.
export default function ChatComposer({
  onDraft, inputRef, pending, busy, inFlight, running, stopping, cancelRequested,
  commands, onCommand, installed, onDropPreset, staged, onUnstage, onOpenMemory,
  context, choices, current, fallbackLabel, contextWindow, effort, pickerDisabled, onPickModel, onSubmit,
  agents, agent, onPickAgent,
  hasConversation, onAddImages, richRef, draft, uploading = false,
}: {
  onDraft: (value: string) => void
  inputRef: RefObject<HTMLDivElement | null>
  /** The editor's imperative side: putting a picture where the cursor is. */
  richRef: RefObject<RichComposerHandle | null>
  draft: string
  uploading?: boolean
  pending: PendingQuestion | null
  busy: boolean
  inFlight: boolean
  running: boolean
  stopping: boolean
  cancelRequested: boolean
  commands: Preset[]
  onCommand: (line: string) => void
  installed: Preset[]
  onDropPreset: (key: string) => void
  staged: StagedPreset[]
  onUnstage: (preset: StagedPreset) => void
  onOpenMemory: (scope: 'memory' | 'note') => void
  context?: ChatContext
  choices: ModelChoice[]
  current: ModelChoice | null
  fallbackLabel?: string
  contextWindow: number
  effort: ReasoningEffort
  pickerDisabled: boolean
  onPickModel: (choice: ModelChoice, contextWindow: number, effort: ReasoningEffort) => void
  /** Which agent a new thread starts from. Absent once a thread exists: its agent is copied in. */
  agents?: Agent[]
  agent?: Agent | null
  onPickAgent?: (agent: Agent | null) => void
  onSubmit: () => void
  hasConversation: boolean
  onAddImages: (files: File[]) => void
}) {
  const { t } = useI18n()
  const boxRef = useRef<HTMLFormElement>(null)
  // Read off the badge that was clicked: the editor is uncontrolled, and its badges carry the id.
  const [shown, setShown] = useState<string | null>(null)
  const [height, setHeight] = useState<number | null>(null)
  const [matchIndex, setMatchIndex] = useState(0)
  const active = commands.length > 0 && !pending
  const signature = commands.map((one) => one.key).join()
  const dragEnd = useRef<(() => void) | null>(null)
  useEffect(() => () => dragEnd.current?.(), [])

  useEffect(() => setMatchIndex(0), [signature])

  const resize = (event: React.PointerEvent<HTMLDivElement>) => {
    event.preventDefault()
    dragEnd.current?.()
    const start = event.clientY
    const from = boxRef.current?.offsetHeight ?? 96
    const move = (next: PointerEvent) => setHeight(Math.min(window.innerHeight * 0.6, Math.max(96, from + start - next.clientY)))
    const end = () => { window.removeEventListener('pointermove', move); window.removeEventListener('pointerup', end); dragEnd.current = null }
    dragEnd.current = end
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', end)
  }
  const choose = () => `/${commands[matchIndex]?.key ?? commands[0].key}`

  return <>
    <div className="wb-composer-handle" role="separator" aria-orientation="horizontal" aria-label={t('workbench.resizeComposer')} onPointerDown={resize} />
    <ComposerPrimitive.Root className="wb-composer wb-aui-composer aui-composer" ref={boxRef} style={height ? { height } : undefined}>
      <ComposerPrimitive.Quote className="wb-composer-quote">
        <ComposerPrimitive.QuoteText className="wb-composer-quote-text" />
        <ComposerPrimitive.QuoteDismiss className="wb-msg-action" aria-label={t('workbench.removeQuote')} title={t('workbench.removeQuote')}><CloseIcon size={14} /></ComposerPrimitive.QuoteDismiss>
      </ComposerPrimitive.Quote>
      <RichComposer handle={richRef} element={inputRef} value={draft} onChange={onDraft}
        onPictureClick={setShown}
        placeholder={pending ? t('workbench.answerInComposer') : t('workbench.placeholder')}
        onPasteFiles={onAddImages} onSend={onSubmit}
        onKeyDown={(event) => {
          if (active) {
            if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
              event.preventDefault()
              setMatchIndex((index) => (index + (event.key === 'ArrowDown' ? 1 : -1) + commands.length) % commands.length)
              return true
            }
            if (event.key === 'Tab') { event.preventDefault(); onDraft(choose()); return true }
            if (event.key === 'Escape') { event.preventDefault(); onDraft(''); return true }
          }
          if (event.key === 'Enter' && !event.shiftKey) {
            if (pending || uploading) { event.preventDefault(); return true }
            if (commands.length) { event.preventDefault(); onCommand(choose()); return true }
          }
          return false
        }} />
      {uploading ? <span className="wb-hint" role="status">{t('workbench.uploadingPictures')}</span> : null}
      {shown ? <ImageLightbox id={shown} onClose={() => setShown(null)} /> : null}
      <PresetCommands open={active} items={commands} index={Math.min(matchIndex, Math.max(0, commands.length - 1))}
        anchor={inputRef} onPick={(preset: Preset) => onCommand(`/${preset.key}`)} />
      <div className="wb-composer-bar">
        <div className="wb-composer-context">
          <MemoryMenu hasConversation={hasConversation} onOpen={onOpenMemory} />
          {installed.map((preset) => <button type="button" key={preset.id} className="wb-hint wb-preset-chip"
            disabled={busy || inFlight} title={t('workbench.presetDropHint')} onClick={() => onDropPreset(preset.key)}>{preset.title}</button>)}
          {staged.map((preset) => <button type="button" key={preset.key} className="wb-hint wb-preset-chip" data-pending="true"
            data-drop={preset.action === 'drop' || undefined} disabled={busy} onClick={() => onUnstage(preset)}>{preset.title}</button>)}
        </div>
        <div className="wb-composer-actions">
          <ContextRing context={context} />
          {agents?.length ? <AgentPicker agents={agents} current={agent ?? null}
            disabled={pickerDisabled} onPick={(next) => onPickAgent?.(next)} /> : null}
          {/* An agent brings its own model, so the picker would be a choice that does nothing. */}
          {agent ? null : <ModelPicker choices={choices} current={current} fallbackLabel={fallbackLabel}
            contextWindow={contextWindow} effort={effort}
            disabled={pickerDisabled}
            onPick={onPickModel} />}
          {running ? <ComposerPrimitive.Cancel className="wb-send wb-send-stop" disabled={stopping || cancelRequested} aria-label={t('workbench.stop')}><StopIcon size={16} /></ComposerPrimitive.Cancel>
            : <ComposerPrimitive.Send className="wb-send" disabled={(!current && !agent) || busy || uploading} aria-label={t('workbench.send')}><SendIcon size={16} /></ComposerPrimitive.Send>}
        </div>
      </div>
    </ComposerPrimitive.Root>
  </>
}
