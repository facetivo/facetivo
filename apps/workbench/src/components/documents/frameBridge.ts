// The one wire between a page running in a frame and this application.
//
// A frame with `allow-scripts` and no `allow-same-origin` has an opaque origin: no cookie, no
// storage, and `connect-src 'none'` — it cannot reach the network at all, and that is the property
// the whole sandbox rests on. So a page that wants live data cannot fetch it; it can only ask the
// window that hosts it. That window runs the query as the *reader*, through the same service a
// chart fence uses, and nothing the page says can raise that ceiling.
//
// The ask does not travel over `window`: an opaque origin reports `event.origin === 'null'`, which
// is no origin at all, so a message on `window` cannot be attributed to the frame that sent it —
// two frames on one page would be indistinguishable. The channel below is opened once, per frame,
// and its far end is transferred in: the port is a private handle, and no other frame can reach it.

import type { DatasetRange } from '@console/types'

export interface FrameAnswer {
  columns: string[]
  rows: unknown[][]
  rowCount: number
  truncated: boolean
  elapsedMs: number
  /**
   * One entry per bucket of a range, in the order they cover the window — set only when the ask
   * carried a window. A bucket with no rows contributes nothing to `rows`, so this is the only way a
   * page can tell a quiet day from a day nobody read.
   */
  slices?: { start: string; computedAt: string }[]
}

// Runs inside the frame, in the head, before the page's own scripts: `facetivo` has to exist by the
// time a page reaches its first line, and the port it needs has not arrived yet. Asks queue until
// it does, so a page never has to know about the handshake.
export const FRAME_BRIDGE = `
(function () {
  var port = null;
  var queue = [];
  var waiting = {};
  var seq = 0;

  function settle(id, message) {
    var slot = waiting[id];
    if (!slot) return;
    delete waiting[id];
    clearTimeout(slot.timer);
    if (message.ok) {
      slot.resolve(message.answer);
      return;
    }
    // A refusal says where as well as what: telling a page that some fields need attention leaves
    // it pointing at nothing, while naming the clause it built wrong is something it can show.
    // The paths ride on the error too, so a page that only logs err.message still reads them.
    var fields = message.fields || {};
    var reasons = Object.keys(fields).sort().map(function (at) {
      return at + ': ' + fields[at];
    });
    var text = message.message || 'that data could not be read';
    if (reasons.length) text += ' ' + reasons.join('; ');
    var error = new Error(text);
    error.code = message.code || 'failed';
    error.fields = fields;
    slot.reject(error);
  }

  addEventListener('message', function (event) {
    var data = event.data;
    if (!data || !data.facetivoBridge) return;
    var transferred = event.ports && event.ports[0];
    if (!transferred) return;
    port = transferred;
    port.onmessage = function (message) {
      var body = message.data;
      if (body && body.type === 'answer' && typeof body.id === 'string') settle(body.id, body);
    };
    while (queue.length) port.postMessage(queue.shift());
  });

  window.facetivo = {
    version: 1,
    // ask('shop-orders-pg', { select: [...] }, { label: 'region filter' })
    // ask('shop-orders-pg', { select: [...] }, { label: 'region filter', range: { from, to, zone } })
    //   -> Promise<{ columns, rows, rowCount, truncated, elapsedMs }>
    //
    // The third argument names what is being read — the control, the card, the table. It travels
    // nowhere on success; when the ask is refused it is what turns "the page could not read its
    // data" into "the region filter could not read its data".
    //
    // It also carries the window, when there is one. A range is not part of the question: the tree
    // says what is asked and the window says which slices of it are read, so a page that draws a
    // moving series — last thirty days, by day — sends the window here and gets back the buckets
    // that were already read instead of asking for the whole span again.
    ask: function (dataset, question, options) {
      return new Promise(function (resolve, reject) {
        var id = 'a' + ++seq;
        waiting[id] = {
          resolve: resolve,
          reject: reject,
          timer: setTimeout(function () {
            delete waiting[id];
            reject(new Error('no answer came back'));
          }, 20000)
        };
        var label = options && typeof options.label === 'string' ? options.label : '';
        var item = { type: 'ask', id: id, dataset: dataset, question: question, label: label };
        var window = options && options.range;
        if (window && typeof window === 'object' &&
            typeof window.from === 'string' && typeof window.to === 'string') {
          item.range = { from: window.from, to: window.to };
          if (typeof window.zone === 'string' && window.zone !== '') item.range.zone = window.zone;
        }
        if (port) port.postMessage(item);
        else queue.push(item);
      });
    }
  };
})();
`

interface AskMessage {
  type: 'ask'
  id: string
  dataset: string
  question: Record<string, unknown>
  /** What the page calls the thing it is reading. Page-authored, and capped before it is used. */
  label?: string
  /** The window, when the page asked over one. Also page-authored, and checked field by field. */
  range?: DatasetRange
}

// A page is arbitrary code, so the window it sends is checked here rather than at the request: a
// `range` that is half-written would otherwise become a validation error the page cannot interpret,
// and an unknown field would be dropped in silence.
function isRange(value: unknown): value is DatasetRange {
  if (!value || typeof value !== 'object') return false
  const window = value as Partial<DatasetRange>
  if (typeof window.from !== 'string' || typeof window.to !== 'string') return false
  if (window.zone !== undefined && typeof window.zone !== 'string') return false
  return true
}

function isAsk(value: unknown): value is AskMessage {
  if (!value || typeof value !== 'object') return false
  const message = value as Partial<AskMessage>
  if (
    message.type !== 'ask' ||
    typeof message.id !== 'string' ||
    typeof message.dataset !== 'string' ||
    !message.question ||
    typeof message.question !== 'object'
  ) {
    return false
  }
  return message.range === undefined || isRange(message.range)
}

// A page names its own controls, and the name ends up in a report a person reads: it is capped
// here rather than trusted, because a page in a loop can put anything in it.
const LABEL_LIMIT = 60

// The frame is handed a port and answers arrive on it. Whatever the page sends is data from
// arbitrary code, so it is checked before it becomes a request: a dataset name, a question object,
// and nothing else — the token, the actor and the limits are decided on this side.
export function openBridge(
  frame: HTMLIFrameElement,
  ask: (
    dataset: string,
    question: Record<string, unknown>,
    label: string,
    range?: DatasetRange,
  ) => Promise<FrameAnswer>,
): () => void {
  const channel = new MessageChannel()
  const port = channel.port1

  port.onmessage = (event: MessageEvent) => {
    const message = event.data
    if (!isAsk(message)) return
    const label = typeof message.label === 'string' ? message.label.slice(0, LABEL_LIMIT) : ''
    void (async () => {
      try {
        const answer = await ask(message.dataset, message.question, label, message.range)
        port.postMessage({ type: 'answer', id: message.id, ok: true, answer })
      } catch (error) {
        const failure = error as { code?: string; message?: string; fields?: Record<string, string> }
        port.postMessage({
          type: 'answer',
          id: message.id,
          ok: false,
          code: failure.code ?? 'failed',
          message: failure.message ?? String(error),
          // The per-field reasons travel with the refusal: they name the clause, and the page is
          // the only thing that knows what it built.
          fields: failure.fields ?? {},
        })
      }
    })()
  }

  frame.contentWindow?.postMessage({ facetivoBridge: 1 }, '*', [channel.port2])
  return () => port.close()
}
