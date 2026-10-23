import { lazy, useEffect, useMemo, useState } from 'react'
import { useI18n } from '@console/i18n'
import { useTheme } from '@console/state/theme'
import { inspectMarkup, needsFrame } from './inspectMarkup'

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
// not what it can *reach*. A page that needs neither is never offered the choice.
//
// The list of what a scrubbed reading drops is in docs/document.md, where somebody who wants the
// list will look — a reader deciding whether to run a page needs to know what running it means,
// not the schema.
//
// Agreement is per page and per session: the reader said yes to *this* page, and said it a moment
// ago. Remembering it forever would turn one click into a standing permission on a body that can
// change afterwards.
const consentKey = (slug: string) => `facetivo.docRun.${slug}`

function consented(slug: string): boolean {
  try {
    return sessionStorage.getItem(consentKey(slug)) === '1'
  } catch {
    return false
  }
}

// One way only. Once the page has run, its code has run: an "undo" would take back the picture and
// leave the execution, so offering one would be a promise the pane cannot keep. The decision is
// asked once and the answer stands — a new session asks again.
function allow(slug: string): void {
  try {
    sessionStorage.setItem(consentKey(slug), '1')
  } catch {
    // A browser that refuses storage asks again next time — which is the safe way to fail.
  }
}

export default function HtmlPane({
  slug,
  text,
  onSendToAgent,
}: {
  slug: string
  text: string
  /** Where a failure of this page goes when the reader decides the agent should hear about it. */
  onSendToAgent?: (text: string) => void
}) {
  const { t } = useI18n()
  const { choice } = useTheme()
  const needs = useMemo(() => inspectMarkup(text), [text])
  const wanted = needsFrame(needs)
  const [running, setRunning] = useState(() => consented(slug))
  // A page whose script was edited away stops running, even though the reader once said it could.
  const live = wanted && running

  useEffect(() => {
    setRunning(consented(slug))
  }, [slug])

  if (live) {
    return (
      <ScriptedDocument
        text={text}
        title={t('docs.scriptsFrame')}
        theme={choice}
        slug={slug}
        onSendToAgent={onSendToAgent}
      />
    )
  }

  // A handler is code, so it is disclosed as code. Styling is not, and saying "runs code" about a
  // page that only wanted its own colours would be a warning about nothing.
  const sentence = wanted
    ? needs.script || needs.handler
      ? t('docs.scriptsNotice')
      : t('docs.stylesNotice')
    : t('docs.htmlNotice')

  return (
    <>
      <p className="wb-doc-offer" data-state={wanted ? 'offer' : 'note'}>
        <span>{sentence}</span>
        {wanted ? (
          <button
            type="button"
            onClick={() => {
              setRunning(true)
              allow(slug)
            }}
          >
            {t('docs.scriptsRun')}
          </button>
        ) : null}
      </p>
      <HtmlDocument text={text} />
    </>
  )
}
