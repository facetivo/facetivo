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


export interface FrameAnswer {
  columns: string[]
  rows: unknown[][]
  rowCount: number
  truncated: boolean
  elapsedMs: number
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

  // How long a page waits for an answer. It has to outlast the server's own wall clock or the page
  // always gives up first: the query keeps running on the far side, nobody reads the result, and the
  // page reports a failure that was really a decision it made itself. Five minutes is the platform's
  // default query timeout; a page that knows its dataset is slower asks for longer, up to the
  // longest bound a dataset may set.
  var TIMEOUT_DEFAULT = 300000;
  var TIMEOUT_MIN = 1000;
  var TIMEOUT_MAX = 3600000;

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
    //   -> Promise<{ columns, rows, rowCount, truncated, elapsedMs }>
    //
    // The third argument names what is being read — the control, the card, the table. It travels
    // nowhere on success; when the ask is refused it is what turns "the page could not read its
    // data" into "the region filter could not read its data".
    //
    // It also carries options.timeoutMs, how long this page is willing to wait. Left out, five minutes;
    // clamped to [1s, 1h]. A page that gives up does not stop the query — it stops waiting for it,
    // and the answer is cached by the time it comes back.
    //
    // A moving series is a question with its dates written in it. There is no window beside the
    // question: two dates are two conditions, and the answer cache is what makes a second read of
    // the same span cheap.
    ask: function (dataset, question, options) {
      return new Promise(function (resolve, reject) {
        var id = 'a' + ++seq;
        var ms = TIMEOUT_DEFAULT;
        if (options && typeof options.timeoutMs === 'number' && isFinite(options.timeoutMs)) {
          ms = Math.min(TIMEOUT_MAX, Math.max(TIMEOUT_MIN, options.timeoutMs));
        }
        waiting[id] = {
          resolve: resolve,
          reject: reject,
          timer: setTimeout(function () {
            delete waiting[id];
            var expired = new Error(
              'no answer came back within ' + Math.round(ms / 1000) + 's'
            );
            expired.code = 'timeout';
            reject(expired);
          }, ms)
        };
        var label = options && typeof options.label === 'string' ? options.label : '';
        var item = { type: 'ask', id: id, dataset: dataset, question: question, label: label };
        if (port) port.postMessage(item);
        else queue.push(item);
      });
    }
  };
})();
`

// What a page may call something, and what a message has to look like to be one. Both are checked
// here because a page is arbitrary code: a message that is not an ask is dropped rather than
// answered, and a label is capped before it is ever used.
const LABEL_LIMIT = 120

interface AskMessage {
  type: 'ask'
  id: string
  dataset: string
  question: Record<string, unknown>
  /** What the page calls the thing it is reading. Page-authored, and capped before it is used. */
  label?: string
}

function isAsk(value: unknown): value is AskMessage {
  if (!value || typeof value !== 'object') return false
  const message = value as Partial<AskMessage>
  return message.type === 'ask' &&
    typeof message.id === 'string' &&
    typeof message.dataset === 'string' &&
    typeof message.question === 'object' &&
    message.question !== null
}

export function openBridge(
  frame: HTMLIFrameElement,
  ask: (
    dataset: string,
    question: Record<string, unknown>,
    label: string,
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
        const answer = await ask(message.dataset, message.question, label)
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
