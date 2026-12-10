import { useI18n } from '@console/i18n'
import { useTheme } from '@console/state/theme'
import ScriptedDocument, { type AskFailure } from './ScriptedDocument'

export default function HtmlPane({ text, onFailure, frameTitle, queryGroupId }: {
  text: string
  onFailure?: (failure: AskFailure | null) => void
  frameTitle?: string
  queryGroupId: string
}) {
  const { t } = useI18n()
  const { choice } = useTheme()
  if (!text.trim()) return null

  return <ScriptedDocument text={text} title={frameTitle ?? t('docs.scriptsFrame')} theme={choice}
    onFailure={onFailure} queryGroupId={queryGroupId} />
}
