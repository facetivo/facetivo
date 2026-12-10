// The one wire between a page running in a frame and this application.
//
// A frame with `allow-scripts` and no `allow-same-origin` has an opaque origin: no cookie, no
// storage, and `connect-src 'none'` — it cannot reach the network at all, and that is the property
// the whole sandbox rests on. So a page that wants live data cannot fetch it; it can only ask the
// window that hosts it. That window issues the requested operation as the *reader*.
//
// The ask does not travel over `window`: an opaque origin reports `event.origin === 'null'`, which
// is no origin at all, so a message on `window` cannot be attributed to the frame that sent it —
// two frames on one page would be indistinguishable. The channel below is opened once, per frame,
// and its far end is transferred in: the port is a private handle, and no other frame can reach it.
//
// A page can ask for a live answer, submit a run and poll it, or read a saved answer.

import type { DatasetQueryState } from '@console/types'

export const FRAME_RPC_TIMEOUT = 30000

export interface FrameAnswer {
  columns: string[]
  rows: unknown[][]
  rowCount: number
  truncated: boolean
  elapsedMs: number
  /**
   * When these numbers were true, for an answer that was read rather than asked for. A live answer
   * is true now, so it carries nothing: a reader who wants to date it prints the time it arrived.
   */
  computedAt?: string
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

  // Submission, status and saved-object requests each have a short deadline.
  var TIMEOUT_RPC = ${FRAME_RPC_TIMEOUT};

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

  // One message, one promise. The id, the clock and the queue are the same for both kinds of
  // message — what differs is which fields go on the wire and how long the page is willing to
  // wait, so those are the two arguments.
  function request(fields, ms) {
    return new Promise(function (resolve, reject) {
      var id = 'm' + ++seq;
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
      var message = {};
      for (var key in fields) message[key] = fields[key];
      message.id = id;
      if (port) port.postMessage(message);
      else queue.push(message);
    });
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

  function query(type, sql, options, ms) {
    return request({
      type: type,
      sql: String(sql),
      domainId: options && typeof options.domainId === 'string' ? options.domainId : '',
      label: options && typeof options.label === 'string' ? options.label : ''
    }, ms);
  }

  window.facetivo = {
    version: 1,
    // ask('select region, count(*) from "shop-orders-pg" group by 1', { label: 'region filter' })
    //   -> Promise<{ columns, rows, rowCount, truncated, elapsedMs }>
    //
    // A statement, not a tree: it names the dataset it reads, so a page says one thing instead of
    // two that have to agree.
    //
    // The options label names what is being read — the control, the card, the table. It travels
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
    ask: function (sql, options) {
      var ms = TIMEOUT_DEFAULT;
      if (options && typeof options.timeoutMs === 'number' && isFinite(options.timeoutMs)) {
        ms = Math.min(TIMEOUT_MAX, Math.max(TIMEOUT_MIN, options.timeoutMs));
      }
      return query('ask', sql, options, ms);
    },
    // submit(sql, { label, domainId }) -> Promise<{ runId }>
    submit: function (sql, options) {
      return query('submit', sql, options, TIMEOUT_RPC);
    },
    // poll(runId) -> Promise<{ status, answer?, error? }> for one status read.
    poll: function (runId) {
      return request({ type: 'poll', runId: String(runId) }, TIMEOUT_RPC);
    },
    // release(runId) -> Promise<void> once the finished result has been read.
    release: function (runId) {
      return request({ type: 'release', runId: String(runId) }, TIMEOUT_RPC);
    },
    // object('the id an answer was put away under')
    //   -> Promise<{ columns, rows, rowCount, truncated, elapsedMs, computedAt }>
    //
    // Reads, never writes: the id is in the page's own text, put there when the page was written, and
    // the answer behind it was stored in the conversation that wrote it. Nothing here can store
    // anything — this frame has no storage and no identity to own a row.
    //
    // The same fields an ask resolves to, plus when they were true. A page that shows figures which
    // were settled reads this rather than asking again, so a refresh costs the warehouse nothing.
    //
    // A stored answer can be gone — deleted, or reclaimed long after its conversation — and it can
    // belong to somebody else, in which case this rejects exactly as a missing one does. That is not
    // a failure to report: it is the page's cue to ask for the same data instead.
    object: function (id) {
      return request({ type: 'object', objectId: String(id) }, TIMEOUT_RPC);
    },
    // objects({ prefix: 'document/<id>/revenue', meta: { period: 'week-45' }, limit: 1 })
    //   -> Promise<{ items: [{ id, kind, prefix, meta, createdAt, size }], more }>
    //
    // What the reader can see, newest first, narrowed by an optional prefix and by pairs. Both are
    // filters this page chooses for itself, over rows it could have found without naming anything:
    // what it may read is decided by the workspace the rows were put in, not by anything sent here.
    // A shorter prefix is more rows, so a page that asks for its own id gets every figure it has,
    // not just the last one. Every pair named has to be there, and nothing else has to be, so a page
    // can ask about one of its parts without knowing what else was put beside it.
    //
    // A page is written again and again, so it cannot carry ids; what it can say is which part of
    // itself it means, by the prefix those parts were written under.
    //
    // Rows, not answers: a listing is what to choose from, and the one chosen is read with
    // object(id). Drawing therefore takes two calls the first time and one after that, because the
    // second cannot change.
    objects: function (filter) {
      var meta = {};
      var asked = filter && filter.meta ? filter.meta : {};
      for (var key in asked) meta[key] = String(asked[key]);
      var prefix = filter && filter.prefix ? String(filter.prefix) : '';
      var limit = filter && filter.limit ? filter.limit : 20;
      var before = filter && filter.before ? filter.before : '';
      return request({
        type: 'objects',
        prefix: prefix,
        meta: meta,
        limit: limit,
        before: before
      }, TIMEOUT_RPC);
    }
  };
})();
`

// What a page may call something, and what a message has to look like to be one. Both are checked
// here because a page is arbitrary code: a message that is not an ask is dropped rather than
// answered, and a label is capped before it is ever used.
const LABEL_LIMIT = 120

interface QueryMessage {
  type: 'ask' | 'submit'
  id: string
  sql: string
  domainId?: string
  /** What the page calls the thing it is reading. Page-authored, and capped before it is used. */
  label?: string
}

interface RunMessage {
  type: 'poll' | 'release'
  id: string
  runId: string
}

interface ObjectMessage {
  type: 'object'
  id: string
  /** The id the page is drawing. Opaque to the frame: it never sees the row, only this. */
  objectId: string
}

interface ObjectsMessage {
  type: 'objects'
  id: string
  /** One prefix to narrow to, `document/<id>/revenue/`, or empty for everything the reader can see. */
  prefix: string
  /** The pairs a row has to carry, all of them. None means no such filter. */
  meta: Record<string, string>
  limit: number
  /** Where to continue from: the `createdAt` of the oldest row the page already has, or empty. */
  before: string
}

function isQuery(value: unknown): value is QueryMessage {
  if (!value || typeof value !== 'object') return false
  const message = value as Partial<QueryMessage>
  return (message.type === 'ask' || message.type === 'submit') &&
    typeof message.id === 'string' &&
    typeof message.sql === 'string' &&
    (message.domainId === undefined || typeof message.domainId === 'string')
}

function isRunMessage(value: unknown): value is RunMessage {
  if (!value || typeof value !== 'object') return false
  const message = value as Partial<RunMessage>
  return (message.type === 'poll' || message.type === 'release') &&
    typeof message.id === 'string' && typeof message.runId === 'string'
}

function isObjectMessage(value: unknown): value is ObjectMessage {
  if (!value || typeof value !== 'object') return false
  const message = value as Partial<ObjectMessage>
  return message.type === 'object' &&
    typeof message.id === 'string' &&
    typeof message.objectId === 'string' &&
    message.objectId.trim() !== ''
}

// A page can ask what is held, and the limit is a number it does not get to make enormous: a
// listing is read by something that draws, and a page asking for a thousand rows is a page that will
// draw none of them.
const LIST_LIMIT = 50

// A filter is pairs of words, so a value that is not a string is a page sending something the server
// would have to guess at. Guessing is what this side does not do with a message from a frame.
function isPairs(value: unknown): value is Record<string, string> {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return false
  return Object.values(value).every((item) => typeof item === 'string')
}

function isObjects(value: unknown): value is ObjectsMessage {
  if (!value || typeof value !== 'object') return false
  const message = value as Partial<ObjectsMessage>
  return message.type === 'objects' &&
    typeof message.id === 'string' &&
    (message.prefix === undefined || typeof message.prefix === 'string') &&
    (message.meta === undefined || isPairs(message.meta)) &&
    (message.before === undefined || typeof message.before === 'string')
}

/** One thing held for a page, without its bytes: what a page chooses from. */
export interface FrameHeld {
  id: string
  kind: string
  /** Where it sits, prefix and generated name together: what makes a row findable again. */
  prefix?: string
  meta: Record<string, string>
  /** When the bytes were put away — the cursor to pass back as `before` for the next page. */
  createdAt: string
  size: number
}

/** What this application answers a frame with. One per thing a page may name. */
export interface FrameHandlers {
  ask: (sql: string, label: string, domainId: string) => Promise<FrameAnswer>
  submit: (sql: string, label: string, domainId: string) => Promise<{ runId: string }>
  poll: (runId: string) => Promise<DatasetQueryState>
  release: (runId: string) => Promise<void>
  object: (objectId: string) => Promise<FrameAnswer>
  objects: (filter: {
    prefix: string
    meta: Record<string, string>
    limit: number
    before: string
  }) => Promise<{ items: FrameHeld[]; more: boolean }>
}

/**
 * Opens the channel to one frame and answers what it sends over it.
 *
 * Every reader runs as the person looking at the page: the frame holds no credential, so what it can
 * read is what they can read. No handler can be made to answer for somebody else by anything the page
 * sends — the filters are the page's, the authority is the reader's, and the only thing a page can
 * narrow is how much of its own reader's view it looks at.
 */
export function openBridge(frame: HTMLIFrameElement, handlers: FrameHandlers): () => void {
  const channel = new MessageChannel()
  const port = channel.port1

  // One reply for every kind of message. A page reads a refusal the same way whether what it wanted
  // was a query it wrote, a row somebody put away, or a listing of its own: three shapes of failure
  // would be three things to handle for a difference the page cannot see.
  const answer = async <T,>(id: string, work: () => Promise<T>) => {
    try {
      port.postMessage({ type: 'answer', id, ok: true, answer: await work() })
    } catch (error) {
      const failure = error as { code?: string; message?: string; fields?: Record<string, string> }
      port.postMessage({
        type: 'answer',
        id,
        ok: false,
        code: failure.code ?? 'failed',
        message: failure.message ?? String(error),
        // The per-field reasons travel with the refusal: they name the clause, and the page is
        // the only thing that knows what it built.
        fields: failure.fields ?? {},
      })
    }
  }

  port.onmessage = (event: MessageEvent) => {
    const message = event.data
    if (isQuery(message)) {
      const label = typeof message.label === 'string' ? message.label.slice(0, LABEL_LIMIT) : ''
      const work = handlers[message.type]
      void answer<FrameAnswer | { runId: string }>(message.id, () => work(message.sql, label, message.domainId?.trim() ?? ''))
      return
    }
    if (isRunMessage(message)) {
      void answer<DatasetQueryState | void>(message.id, () => handlers[message.type](message.runId))
      return
    }
    if (isObjectMessage(message)) {
      void answer(message.id, () => handlers.object(message.objectId))
      return
    }
    if (isObjects(message)) {
      const limit = Math.min(LIST_LIMIT, Math.max(1, Math.trunc(message.limit) || 1))
      void answer(message.id, () =>
        handlers.objects({
          prefix: message.prefix ?? '',
          meta: message.meta ?? {},
          limit,
          before: message.before ?? '',
        }))
    }
  }

  frame.contentWindow?.postMessage({ facetivoBridge: 1 }, '*', [channel.port2])
  return () => port.close()
}
