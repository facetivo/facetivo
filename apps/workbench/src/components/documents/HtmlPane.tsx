import { lazy } from 'react'
import { useI18n } from '@console/i18n'
import { useTheme } from '@console/state/theme'
import type { AskFailure } from './ScriptedDocument'

// Reading a page as HTML means parsing it, and a parser is its own dependency. A markdown page
// never asks for it, so it arrives with the first page declared as markup.
const HtmlDocument = lazy(() => import('./HtmlDocument'))
const ScriptedDocument = lazy(() => import('./ScriptedDocument'))

// The reading pane for a page written as markup. Two ways to read the same body:
//
//   scrubbed — parsed into a tree and drawn from an allowlist, inside this application's DOM;
//   as written — the body handed to a sandboxed frame, scripts, styles and all.
//
// Which one is in use is the reader's to say, but it is not a permission the reader grants: the
// frame cannot reach this application either way, so saying yes changes what the page can *do*,
// not what it can *reach*.
//
// The decision is not made here. What a body needs (`inspectMarkup`) and whether it may run
// (`runConsent`, by digest) are both facts the editor above already has, and the row that asks is
// part of the pane's notice band — outside the scrolling document, so it does not travel with the
// text it is about. This component draws a body and says what it is reading; that is all.
//
// The list of what a scrubbed reading drops is in docs/document.md, where somebody who wants the
// list will look — a reader deciding whether to run a page needs to know what running it means,
// not the schema.
export default function HtmlPane({
  text,
  wanted,
  running,
  onFailure,
}: {
  text: string
  /** The body needs a frame at all: something in it is code, a style or a handler. */
  wanted: boolean
  /** The frame may run this body: it was allowed, or its author is writing it here. */
  running: boolean
  /** A refusal the pane above should show, or `null` once there is nothing to show. */
  onFailure?: (failure: AskFailure | null) => void
}) {
  const { t } = useI18n()
  const { choice } = useTheme()

  // A page with no body draws nothing at all. It is not a state to explain: there is no text under
  // this pane to be reading, so a sentence about what that text would do — scripts not running,
  // styles not applied — describes something that is not on the page.
  if (text.trim() === '') return null

  if (running) {
    return (
      <ScriptedDocument
        text={text}
        title={t('docs.scriptsFrame')}
        theme={choice}
        onFailure={onFailure}
      />
    )
  }

  // A page that needs nothing is read as content, and saying so is a note about reading rather than
  // a state the reader decides: it stays with the page, under the text it describes. A page that
  // does need something is already explained by the row above, so it gets no second sentence.
  return (
    <>
      {wanted ? null : <p className="wb-doc-note">{t('docs.htmlNotice')}</p>}
      <HtmlDocument text={text} />
    </>
  )
}
