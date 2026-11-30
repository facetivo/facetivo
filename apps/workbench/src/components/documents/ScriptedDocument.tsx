import { useEffect, useMemo, useRef, useState } from 'react'
import { workbenchApi as api } from '@console/lib/api'
import type { DatasetAnswer } from '@console/types'
import type { ThemeChoice } from '@console/state/theme'
import { FRAME_BRIDGE, openBridge } from './frameBridge'
import type { FrameAnswer } from './frameBridge'
import { useSpace } from '../../state/space'

// What a failed ask leaves behind: the code, the sentence, the paths that were refused, the name
// the page gave the control, and the question it sent.
//
// It travels up to the pane rather than being shown here: a page is somebody's document, and the
// application's own notices belong on the application's edge, not inside the text.
export interface AskFailure {
  code: string
  message: string
  fields: Record<string, string>
  /** The page's own name for what it was reading — a control, a card, a table. */
  label: string
  /** The query the page built, clipped: it is the page's own construction, not the answer's. */
  query: string
}

// A question a page builds can be a page long, and a report is read by a person and a model with
// better things to spend their context on. Enough to recognise the shape, with the cut marked.
const QUERY_LIMIT = 600

const clippedQuery = (question: Record<string, unknown>): string => {
  let text: string
  try {
    text = JSON.stringify(question) ?? ''
  } catch {
    return ''
  }
  return text.length > QUERY_LIMIT ? `${text.slice(0, QUERY_LIMIT)}…` : text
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

// What a stored answer looks like to a page: one shape, whether the page named an id or a part of
// itself. A page that falls back from a snapshot to a live query must not have to reshape its data,
// so the two cannot differ in anything but `computedAt` — and that is the answer's own field, since
// the store keeps bytes and does not read them.
function asFrameAnswer(answer: DatasetAnswer | undefined): FrameAnswer {
  // Something that was put away and is not an answer — a page, a list, bytes nobody named — is not a
  // failure to report: the page asked for figures and got something else, which is its own bug.
  if (!answer || !Array.isArray(answer.rows)) {
    throw Object.assign(new Error('that object does not hold an answer a page can draw'), {
      code: 'not_an_answer',
    })
  }
  return {
    columns: answer.columns,
    rows: answer.rows,
    rowCount: answer.rowCount,
    truncated: answer.truncated,
    elapsedMs: answer.elapsedMs,
    computedAt: answer.computedAt,
  }
}

export default function ScriptedDocument({
  text,
  title,
  theme,
  onFailure,
}: {
  text: string
  title: string
  theme: ThemeChoice
  /** A refusal the pane should show — or `null`, once there is nothing to show. */
  onFailure?: (failure: AskFailure | null) => void
}) {
  const { homeKey } = useSpace()
  const frame = useRef<HTMLIFrameElement>(null)
  const unlink = useRef<(() => void) | null>(null)
  const [height, setHeight] = useState(320)

  const page = useMemo(
    () =>
      `<!doctype html><html><head><meta charset="utf-8">` +
      `<meta http-equiv="Content-Security-Policy" content="${CSP}">` +
      `<style>${skin(theme)}</style><script>${BOOTSTRAP}${FRAME_BRIDGE}</script>` +
      `</head><body>${text}</body></html>`,
    [text, theme],
  )

  // An edit is a new page: whatever the last one failed at is not a fact about this one.
  useEffect(() => {
    onFailure?.(null)
  }, [text, onFailure])

  // A reloaded page is a new document with a new channel: the one from the page before it belongs
  // to a window that no longer exists, and is closed rather than left open.
  useEffect(() => () => unlink.current?.(), [])

  // Leaving the page leaves its failures behind: the notice belongs to the document on screen.
  useEffect(() => () => onFailure?.(null), [onFailure])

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

  // What a failure is worth handing on. Two of these lines are the server's — the code, the
  // sentence, the refused paths — and two are the page's: the name it gave the control and the
  return (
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
        unlink.current = openBridge(element, {
          ask: async (sql, label, domainId) => {
            // The reader's own credentials, through the same request a chart fence makes: a page
            // asks, and what it is allowed to see is answered by what the reader is allowed to see.
            try {
              // The page writes a statement; it names the dataset it reads itself, so nothing is
              // assembled here.
              const answer = await api.askStatement(sql, homeKey, domainId)
              onFailure?.(null)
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
              onFailure?.({
                code: refused.code ?? 'failed',
                message: refused.message ?? String(error),
                fields: refused.fields ?? {},
                label,
                query: clippedQuery({ sql, ...(domainId ? { domainId } : {}) }),
              })
              // The page still gets its rejection: this is a second reader of the same failure,
              // not a replacement for the one the page asked for.
              throw error
            }
          },
          object: async (objectId) => {
            // Read as the reader too, through the same request a chart fence makes. Nothing is
            // stored here: the id was put into the page when it was written, and what sits behind it
            // was put away by the conversation that wrote it.
            //
            // A stored answer that is not there — deleted, reclaimed, or somebody else's — is the
            // page's own fallback: it asks for the same data instead. So nothing is reported to the
            // pane here, because a notice for a page working as written is noise about a decision it
            // made.
            return asFrameAnswer(await api.storedObjectBody<DatasetAnswer>(objectId))
          },
          objects: async ({ prefix, meta, limit, before }) => {
            // The filters are the page's own. It names a prefix and a set of pairs, and both select
            // among rows its reader could have found without naming anything — so nothing it sends
            // can reach a row that reader cannot read, and nothing it leaves out hides one it was
            // written to draw.
            //
            // Rows only. Drawing takes the listing and then one `object(id)` — two requests the
            // first time, and the second one cannot change, so a reload costs the listing alone.
            const held = await api.storedObjects({
              prefix: prefix || undefined,
              meta,
              limit,
              before: before || undefined,
            })
            return {
              // Whether there is another page is said, not inferred: a page that came back full
              // looks exactly like one that ended, and finding out by asking again costs a request.
              more: held.more,
              items: held.items.map((item) => ({
                id: item.id,
                kind: item.kind,
                prefix: item.prefix,
                meta: item.meta ?? {},
                createdAt: item.createdAt,
                size: item.size,
              })),
            }
          },
        })
      }}
      style={{ height }}
    />
  )
}
