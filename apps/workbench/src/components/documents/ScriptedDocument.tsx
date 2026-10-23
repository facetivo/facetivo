import { useEffect, useMemo, useRef, useState } from 'react'
import { api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import type { ThemeChoice } from '@console/state/theme'
import { FRAME_BRIDGE, openBridge } from './frameBridge'
import { copyText } from '../../clipboard'

// What a failed ask leaves behind: the code, the sentence, and the paths that were refused.
interface AskFailure {
  code: string
  message: string
  fields: Record<string, string>
}

// A page read *as written*: its scripts run, its stylesheets apply, and none of it touches this
// application.
//
// The wall is the sandbox, not the prompt. `allow-scripts` without `allow-same-origin` gives the
// frame an opaque origin, so inside it `document.cookie` throws, `localStorage` throws, and the
// parent document is unreachable. Adding `allow-same-origin` to that list would hand the page this
// application's origin and undo all of it — which is why it is absent and why it should stay absent.
//
// What is left is a page that can do what a page does: draw, sort, filter, animate, and complain
// in its own console. Forms do not submit, windows do not open, and the frame cannot navigate the
// application, because none of the permissions that would allow it are granted.
const CSP = [
  "default-src 'none'",
  // Inline code and the CDN a report was written against. `'unsafe-eval'` is here because chart
  // libraries still compile expressions; inside this frame it buys nothing an inline script did
  // not already have.
  "script-src 'unsafe-inline' 'unsafe-eval' https:",
  "style-src 'unsafe-inline' https:",
  "img-src data: blob: https:",
  "font-src data: https:",
  "media-src data: blob: https:",
  // A report carries its data. Reaching a server from here would be a request nobody can see and
  // nobody asked for, and live data is what a dataset is for — not what a page's script is for.
  "connect-src 'none'",
  "form-action 'none'",
  "base-uri 'none'",
].join('; ')

// The frame is as tall as what it drew, so the reading pane keeps one scrollbar rather than two.
// A `postMessage` from an opaque origin has no origin to check, so the check is the window it came
// from. It also reports when asked, because the first report can arrive before the pane has
// attached its listener — and a height that was reported once and never again would stay wrong.
const BOOTSTRAP = `
(function () {
  var last = -1;
  // What the page drew, not what the frame can show. \`documentElement.scrollHeight\` is at least
  // the viewport, and the viewport is this height — measuring it would make the height a ratchet
  // that only ever grows, and a page that got shorter would keep the frame it once needed.
  function measure() {
    var body = document.body;
    if (!body) return 0;
    var style = getComputedStyle(body);
    return Math.ceil(
      body.getBoundingClientRect().height +
      (parseFloat(style.marginTop) || 0) +
      (parseFloat(style.marginBottom) || 0)
    );
  }
  function report() {
    var height = measure();
    if (height && height !== last) {
      last = height;
      parent.postMessage({ facetivoDocHeight: height }, '*');
    }
  }
  if (window.ResizeObserver) new ResizeObserver(report).observe(document.documentElement);
  addEventListener('load', report);
  addEventListener('message', function (event) {
    if (event.data && event.data.facetivoAskHeight) { last = -1; report() }
  });
  setInterval(report, 400);
})();

// A fragment link resolves against the *parent's* URL, because this document's own URL is
// \`about:srcdoc\`. Left alone, \`<a href="#part-two">\` loads the application inside this frame
// instead of jumping — so the fragment is applied to the document here, where the page's own hash
// routing still hears \`hashchange\`.
addEventListener('click', function (event) {
  var node = event.target;
  while (node && node !== document && !(node.tagName === 'A' && node.getAttribute('href'))) {
    node = node.parentNode;
  }
  if (!node || node === document) return;
  var href = node.getAttribute('href');
  if (!href || href.charAt(0) !== '#') return;
  event.preventDefault();
  location.hash = href.slice(1);
});
`

const SANS =
  "Inter, 'SF Pro Display', -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, 'Noto Sans SC', sans-serif"
const MONO = "ui-monospace, SFMono-Regular, Menlo, 'Courier New', monospace"

// The frame inherits nothing — not the page's CSS variables, not its font size — so the few roles a
// document is read in are resolved once and written out as literal values.
const ROLES = ['text-primary', 'text-tertiary', 'link', 'border-light', 'surface-primary', 'surface-secondary']

function resolve(roles: string[]): Record<string, string> {
  const probe = document.createElement('span')
  probe.setAttribute('aria-hidden', 'true')
  probe.style.cssText = 'position:fixed;top:0;left:-9999px;width:0;height:0'
  document.body.append(probe)
  const resolved: Record<string, string> = {}
  for (const role of roles) {
    probe.style.color = `rgb(var(--${role}))`
    resolved[role] = getComputedStyle(probe).color
  }
  probe.remove()
  return resolved
}

// Two themes, so two skins. Cached because the page is rebuilt on every paused keystroke, and
// resolving six colours — which means a probe element, a layout and a computed style — on each one
// is work a document never sees.
const skins = new Map<ThemeChoice, string>()

function skin(theme: ThemeChoice): string {
  const cached = skins.get(theme)
  if (cached) return cached
  const color = resolve(ROLES)
  const built = `
:root { color-scheme: ${theme}; }
* { box-sizing: border-box; }
html { background: ${color['surface-primary']}; }
body {
  margin: 0;
  background: ${color['surface-primary']};
  color: ${color['text-primary']};
  font-family: ${SANS};
  font-size: 1rem;
  line-height: 1.6;
  overflow-wrap: anywhere;
}
h1, h2, h3, h4, h5, h6 { margin: 1.25em 0 0.5em; line-height: 1.3; font-weight: 600; }
h1 { font-size: 1.375rem; }
h2 { font-size: 1.175rem; }
h3 { font-size: 1.025rem; }
h4, h5, h6 { font-size: 1rem; }
p, ul, ol, table, blockquote, figure, pre { margin: 0 0 0.75rem; }
ul, ol { padding-left: 1.25rem; }
a { color: ${color['link']}; }
img { max-width: 100%; height: auto; }
table { border-collapse: collapse; }
th, td { padding: 0.375rem 0.5rem; border: 1px solid ${color['border-light']}; text-align: left; }
thead th { background: ${color['surface-secondary']}; }
blockquote { margin-left: 0; padding-left: 0.75rem; border-left: 3px solid ${color['border-light']}; color: ${color['text-tertiary']}; }
pre, code { font-family: ${MONO}; font-size: 0.8125rem; }
pre { padding: 0.75rem; border-radius: 8px; background: ${color['surface-secondary']}; overflow-x: auto; }
:not(pre) > code { padding: 0.0625rem 0.25rem; border-radius: 4px; background: ${color['surface-secondary']}; }
hr { margin: 1rem 0; border: 0; border-top: 1px solid ${color['border-light']}; }
figure { margin: 0.75rem 0; }
figcaption { margin-top: 0.25rem; color: ${color['text-tertiary']}; font-size: 0.75rem; }
`
  skins.set(theme, built)
  return built
}

export default function ScriptedDocument({
  text,
  title,
  theme,
  slug,
  onSendToAgent,
}: {
  text: string
  title: string
  theme: ThemeChoice
  /** The page's address, so a failure can name what it was reading. */
  slug?: string
  /** Where a failed ask goes when the reader decides the agent should hear about it. */
  onSendToAgent?: (text: string) => void
}) {
  const { t } = useI18n()
  const frame = useRef<HTMLIFrameElement>(null)
  const unlink = useRef<(() => void) | null>(null)
  const [height, setHeight] = useState(320)
  // The pane sees every ask the page makes, including the ones the page decides to swallow: a page
  // that catches its own error and draws an empty chart is a page whose failure nobody can see.
  const [failure, setFailure] = useState<AskFailure | null>(null)

  const page = useMemo(
    () =>
      `<!doctype html><html><head><meta charset="utf-8">` +
      `<meta http-equiv="Content-Security-Policy" content="${CSP}">` +
      `<style>${skin(theme)}</style><script>${BOOTSTRAP}${FRAME_BRIDGE}</script>` +
      `</head><body>${text}</body></html>`,
    [text, theme],
  )

  // A reloaded page is a new document with a new channel: the one from the page before it belongs
  // to a window that no longer exists, and is closed rather than left open.
  useEffect(() => () => unlink.current?.(), [])

  useEffect(() => {
    const onMessage = (event: MessageEvent) => {
      if (event.source !== frame.current?.contentWindow) return
      const value = (event.data as { facetivoDocHeight?: unknown } | null)?.facetivoDocHeight
      if (typeof value !== 'number' || !Number.isFinite(value)) return
      setHeight(Math.min(20000, Math.max(160, Math.round(value))))
    }
    window.addEventListener('message', onMessage)
    return () => window.removeEventListener('message', onMessage)
  }, [])

  // What a failure is worth handing on: the code, the sentence, and the paths that were refused.
  // The paths are the half a model can act on — "some fields need attention" is not a bug report.
  const report = failure
    ? t('docs.askFailureMessage', {
        page: slug || title,
        detail: [
          `${failure.code}: ${failure.message}`,
          ...Object.entries(failure.fields).map(([at, why]) => `${at}: ${why}`),
        ].join('\n'),
      })
    : ''

  return (
    <>
      <iframe
        ref={frame}
        className="wb-doc-frame"
        title={title}
        sandbox="allow-scripts"
        srcDoc={page}
        referrerPolicy="no-referrer"
        // The frame reports on its own; this is the half of the handshake that survives a first
        // report the pane was not yet listening for.
        onLoad={() => {
          const element = frame.current
          if (!element) return
          element.contentWindow?.postMessage({ facetivoAskHeight: true }, '*')
          unlink.current?.()
          unlink.current = openBridge(element, async (dataset, question) => {
            // The reader's own credentials, through the same request a chart fence makes: a page
            // asks, and what it is allowed to see is answered by what the reader is allowed to see.
            try {
              const answer = await api.askDataset(dataset, question)
              setFailure(null)
              return {
                columns: answer.columns,
                rows: answer.rows,
                rowCount: answer.rowCount,
                truncated: answer.truncated,
                elapsedMs: answer.elapsedMs,
              }
            } catch (error) {
              const refused = error as {
                code?: string
                message?: string
                fields?: Record<string, string>
              }
              setFailure({
                code: refused.code ?? 'failed',
                message: refused.message ?? String(error),
                fields: refused.fields ?? {},
              })
              // The page still gets its rejection: this is a second reader of the same failure,
              // not a replacement for the one the page asked for.
              throw error
            }
          })
        }}
        style={{ height }}
      />
      {/* Sticky rather than fixed: it belongs to this page, and it is only in the way while the
          page it describes is on screen. */}
      {failure ? (
        <div className="wb-doc-askfail" role="status">
          <span className="wb-doc-askfail-text">
            {t('docs.askFailed', { code: failure.code })}
          </span>
          {onSendToAgent ? (
            <button
              type="button"
              className="wb-doc-askfail-send"
              onClick={() => onSendToAgent(report)}
            >
              {t('docs.askFailedSend')}
            </button>
          ) : null}
          <button type="button" onClick={() => void copyText(report)}>
            {t('docs.askFailedCopy')}
          </button>
          <button
            type="button"
            className="wb-doc-askfail-close"
            aria-label={t('docs.askFailedDismiss')}
            onClick={() => setFailure(null)}
          >
            ×
          </button>
        </div>
      ) : null}
    </>
  )
}
