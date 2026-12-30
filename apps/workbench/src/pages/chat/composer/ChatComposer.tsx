import { useEffect, useRef, useState, type RefObject } from 'react'
import { ComposerPrimitive } from '@assistant-ui/react'
import RichComposer, { type RichComposerHandle } from './RichComposer'
import ImageLightbox from '../../../components/content/ImageLightbox'
import { BookOpenIcon, CloseIcon, PlayIcon, RolesIcon, SendIcon, StopIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { Button, Spinner } from '@console/components/ui'
import type { Agent, BriefSummary, ChatContext, HandbookDefaults, PendingQuestion, Preset, PresetKind, ReasoningEffort } from '@console/types'
import ContextRing from './ContextRing'
import ComposerMenu from './ComposerMenu'
import { PresetCommands } from '../../../components/presets/PresetCommands'
import { AgentPicker, ModelPicker, type ModelChoice } from './ChatControls'

export interface StagedPreset {
  action: 'install' | 'drop'
  key: string
  title: string
  kind: PresetKind
}

export default function ChatComposer({
  onDraft, inputRef, pending, busy, inFlight, running, stopping, cancelRequested,
  commands, availablePresets, onCommand, installed, onDropPreset, staged, onStagePreset, onUnstage, onOpenMemory, onOpenOutbound,
  home, briefs, defaults, defaultBriefs, onToggleBrief, onRemoveBrief,
  context, choices, current, fallbackLabel, contextWindow, effort, pickerDisabled, onPickModel, onSubmit,
  agents, agent, onPickAgent, moreAgents,
  hasConversation, onAddImages, richRef, draft, descriptionId, landing = false, uploading = false, modelsLoading = false,
  modelsError, onRetryModels, targetStatus,
}: {
  onDraft: (value: string) => void
  landing?: boolean
  descriptionId?: string
  inputRef: RefObject<HTMLDivElement | null>
  richRef: RefObject<RichComposerHandle | null>
  draft: string
  uploading?: boolean
  modelsLoading?: boolean
  targetStatus?: string
  modelsError?: string
  onRetryModels: () => void
  pending: PendingQuestion | null
  busy: boolean
  inFlight: boolean
  running: boolean
  stopping: boolean
  cancelRequested: boolean
  commands: Preset[]
  availablePresets: Preset[]
  onCommand: (line: string) => void
  installed: Preset[]
  onDropPreset: (preset: Preset) => void
  staged: StagedPreset[]
  onStagePreset: (preset: Preset) => void
  onUnstage: (preset: StagedPreset) => void
  onOpenMemory: (scope: 'memory' | 'note') => void
  onOpenOutbound?: () => void
  home: string
  briefs: Pick<BriefSummary, 'id' | 'title' | 'version'>[]
  defaults?: HandbookDefaults
  defaultBriefs: Pick<BriefSummary, 'id' | 'title' | 'version'>[]
  onToggleBrief: (brief: Pick<BriefSummary, 'id' | 'title' | 'version'>) => void
  onRemoveBrief: (id: string) => void
  context?: ChatContext
  choices: ModelChoice[]
  current: ModelChoice | null
  fallbackLabel?: string
  contextWindow: number
  effort: ReasoningEffort
  pickerDisabled: boolean
  onPickModel: (choice: ModelChoice, contextWindow: number, effort: ReasoningEffort) => void
  agents?: Agent[]
  moreAgents?: { loading: boolean; load: () => void }
  agent?: Agent | null
  onPickAgent?: (agent: Agent | null) => void
  onSubmit: () => void
  hasConversation: boolean
  onAddImages: (files: File[]) => void
}) {
  const { t } = useI18n()
  const contentStatus = uploading ? t('workbench.uploadingPictures') : stopping || cancelRequested ? t('workbench.questionCancelling') : ''
  const modelStatus = targetStatus ?? (!running && !current && !agent ? modelsLoading ? t('workbench.loadingModels') : modelsError
    ? t('workbench.modelsLoadFailed') : choices.length ? t('workbench.chooseModelToContinue') : t('workbench.noModels') : '')
  const boxRef = useRef<HTMLFormElement>(null)
  const [shown, setShown] = useState<string | null>(null)
  const [height, setHeight] = useState<number | null>(null)
  const [matchIndex, setMatchIndex] = useState(0)
  const active = commands.length > 0 && !pending
  const handbookDisabled = busy || inFlight || Boolean(pending)
  const signature = commands.map((one) => one.key).join()
  const drag = useRef<{ pointer: number; start: number; height: number; min: number; max: number } | null>(null)
  useEffect(() => setMatchIndex(0), [signature])

  const dimensions = () => {
    const box = boxRef.current
    const input = box?.querySelector<HTMLElement>('.wb-rich-input')
    const min = Math.max(96, box && input ? (parseFloat(getComputedStyle(input).minHeight) || 0) + box.offsetHeight - input.offsetHeight : 96)
    return { min, max: Math.max(min, Math.floor(window.innerHeight * 0.6)), height: box?.offsetHeight ?? 96 }
  }

  const changeHeight = (next: number, { min, max }: ReturnType<typeof dimensions>) => {
    setHeight(Math.max(min, Math.min(max, next)))
  }
  const endDrag = (event: React.PointerEvent<HTMLDivElement>) => {
    if (drag.current?.pointer === event.pointerId) drag.current = null
  }
  const choose = () => `/${commands[matchIndex]?.key ?? commands[0].key}`
  return <>
    <div className="wb-composer-handle" role="separator" aria-orientation="horizontal" aria-label={t('workbench.resizeComposer')}
      tabIndex={0} onPointerDown={(event) => {
        if (!event.isPrimary || event.button !== 0 || drag.current) return
        event.preventDefault()
        event.currentTarget.setPointerCapture(event.pointerId)
        drag.current = { pointer: event.pointerId, start: event.clientY, ...dimensions() }
      }} onPointerMove={(event) => {
        const activeDrag = drag.current
        if (activeDrag?.pointer === event.pointerId) changeHeight(activeDrag.height + activeDrag.start - event.clientY, activeDrag)
      }} onPointerUp={endDrag} onPointerCancel={endDrag} onLostPointerCapture={endDrag}
      onKeyDown={(event) => {
        if (!['ArrowUp', 'ArrowDown', 'Home', 'End'].includes(event.key)) return
        event.preventDefault()
        const size = dimensions()
        const next = event.key === 'Home' ? size.min : event.key === 'End' ? size.max : size.height + (event.key === 'ArrowUp' ? 24 : -24)
        changeHeight(next, size)
      }} />
    <ComposerPrimitive.Root className="wb-composer wb-aui-composer aui-composer" ref={boxRef} style={height ? { height } : undefined}>
      <div className="wb-composer-references">
        <ComposerPrimitive.Quote className="wb-composer-quote">
          <ComposerPrimitive.QuoteText className="wb-composer-quote-text" />
          <ComposerPrimitive.QuoteDismiss className="wb-msg-action" aria-label={t('workbench.removeQuote')} title={t('workbench.removeQuote')}><CloseIcon size={14} /></ComposerPrimitive.QuoteDismiss>
        </ComposerPrimitive.Quote>
        {briefs.length || staged.length ? <ul className="wb-handbook-references" aria-label={t('handbook.queued')}>
          {briefs.map((one) => <li className="wb-handbook-reference" key={one.id}>
            <BookOpenIcon size={13} /><span title={one.title}>{one.title}</span>
            <button className="wb-msg-action" type="button" aria-label={t('handbook.removeEntry', { title: one.title })}
              title={t('handbook.removeEntry', { title: one.title })} disabled={handbookDisabled} onClick={() => onRemoveBrief(one.id)}><CloseIcon size={12} /></button>
          </li>)}
          {staged.map((one) => <li className="wb-handbook-reference" key={one.key}>
            {one.kind === 'playbook' ? <PlayIcon size={13} /> : <RolesIcon size={13} />}
            <span title={one.title}>{one.title}</span>
            <button className="wb-msg-action" type="button" aria-label={t('common.cancel') + ' ' + one.title}
              title={t('common.cancel')} disabled={handbookDisabled} onClick={() => onUnstage(one)}><CloseIcon size={12} /></button>
          </li>)}
        </ul> : null}
      </div>
      <RichComposer handle={richRef} element={inputRef} value={draft} onChange={onDraft}
        descriptionId={descriptionId}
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
      {shown ? <ImageLightbox id={shown} onClose={() => setShown(null)} /> : null}
      <PresetCommands open={active} items={commands} index={Math.min(matchIndex, Math.max(0, commands.length - 1))}
        anchor={inputRef} onPick={(preset: Preset) => onCommand(`/${preset.key}`)} />
      <div className="wb-composer-bar">
        <div className="wb-composer-tools">
          <ComposerMenu hasConversation={hasConversation} onOpenScratchpad={onOpenMemory} onOpenOutbound={onOpenOutbound}
            composer={boxRef} handbook={{ home, briefs, onToggleBrief, available: availablePresets, installed, defaults,
              defaultBriefs, staged, onStage: onStagePreset, onUnstage, onDrop: onDropPreset, disabled: handbookDisabled }} />
        </div>
        <div className="wb-composer-pickers">
          {agents?.length ? <AgentPicker agents={agents} current={agent ?? null} disabled={pickerDisabled}
            more={moreAgents} onPick={(next) => onPickAgent?.(next)} /> : null}
          {agent ? null : <ModelPicker choices={choices} current={current} fallbackLabel={fallbackLabel}
            contextWindow={contextWindow} effort={effort} disabled={pickerDisabled} onPick={onPickModel} />}
        </div>
        <div className="wb-composer-actions">
          <ContextRing context={context} />
          {running ? <ComposerPrimitive.Cancel className="wb-send wb-send-stop" disabled={stopping || cancelRequested}
            aria-label={t('workbench.stop')} title={t('workbench.stop')}><StopIcon size={16} /></ComposerPrimitive.Cancel>
            : <ComposerPrimitive.Send className="wb-send" disabled={(!current && !agent) || busy || uploading}
              aria-label={t('workbench.send')} title={t('workbench.send')}>
              {landing ? <span>{t('workbench.send')}</span> : null}<SendIcon size={16} />
            </ComposerPrimitive.Send>}
        </div>
      </div>
      {contentStatus || modelStatus ? <div className="wb-composer-info">
        <p role={modelsError && !contentStatus ? 'alert' : 'status'}>
          {!contentStatus && modelsLoading ? <Spinner /> : null}
          {contentStatus || modelStatus}
        </p>
        {!contentStatus && modelStatus && modelsError && !modelsLoading ? <Button size="sm" variant="ghost" title={modelsError}
          onClick={onRetryModels}>{t('common.retry')}</Button> : null}
      </div> : null}
    </ComposerPrimitive.Root>
  </>
}
