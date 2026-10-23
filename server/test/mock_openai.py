"""A stand-in for an OpenAI-compatible endpoint.

It streams with a deliberate pause between chunks: without one the whole reply
lands in a few milliseconds and the workbench's streaming is invisible, which
made it read as a single-shot response. The final chunk carries `usage`, the way
real vendor streams do, so the client has something to test against.

It also refuses what a real vendor refuses — an assistant turn with neither text
nor calls, a tool result answering a call nobody made, a call whose arguments are
not JSON — because a mock that accepts anything hides exactly the bugs the wire
format exists to prevent. `--thinking` adds the one rule specific to reasoning
models: the working-out is streamed on its own channel and must come back on the
turn that made a call.

    python3 server/test/mock_openai.py [--port 9911] [--delay 0.12] [--thinking]

Endpoints: GET {base}/models, POST {base}/chat/completions.
Any key starting with `mock-` is accepted; anything else is a 401.
"""

import argparse
import json
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

# What a summarisation is answered with. The instruction is recognised by its first line, and
# the text is written to look like what a real one produces: decisions, constraints, open
# questions — not a narration of who said what.
SUMMARY_REPLY = """这次会话确定下来的：

- 跨 AZ 的 VPC 流量报表，口径按字节统计，不做月度汇总，也不换算美元。
- 数据源是 Athena 的 dwd_aws_vpc_flow_detail_df，只查最近七天。
- 看板手动刷新，图表默认按天，不用按小时。
- US East 和 SEA 分开看，两边的数字不合并。

还没做：Top 10 的跨 AZ 流向，提了但还没列出来。
"""

# A stub's answer: short, neutral, and obviously not the point of the test it is part of.
PIECES = ['Understood', ' — ', 'noted', '.']

THINKING = False
# Enough pieces that the client can see whether they arrive one frame per token or batched: a
# real model streams its working-out in dozens of short deltas, and that is the shape to copy.
REASONING_PIECES = (
    ['The user wants me to call a tool. ', 'I will pick the one that fits. ']
    + ['Considering the options. '] * 28
)

# The slug the data tools are called with when nothing better is known. A run that has read
# `datasource_list` uses what it was told; this is only for a turn that asks for data without
# having looked, which a real model does too.
FALLBACK_DATA_SOURCE = 'smoke-pg'

# What a model actually writes: a table, a fence long enough to fold, a short one, a list,
# inline code and a link. Asked for by putting "markdown" in the message, so the rendering
# can be looked at without a real model in the loop.
MATH_REPLY = r"""
Formulas, inline and standing on their own:

Inline: $E = mc^2$ and $\frac{a}{b}$.

$$
\int_{0}^{\infty} e^{-x^2}\,dx = \frac{\sqrt{\pi}}{2}
$$
"""

MARKDOWN_LONG_FENCE = '\n'.join(
    ['def compact(message_id, content):']
    + [f'    step_{index} = {index}' for index in range(1, 19)]
    + ['    return message_id, content']
)
MARKDOWN_REPLY = f"""Two columns and a fence, so all of it can be looked at at once.

## What a message carries

| Column | Meaning |
| --- | --- |
| `seq` | the conversation's offset, like a broker offset |
| `status` | `streaming`, `complete` or `partial` |
| `reasoning` | what a thinking model worked out before it spoke |

The long one folds:

```python
{MARKDOWN_LONG_FENCE}
```

A short one does not:

```
$ curl -s localhost:8080/api/health
```

One line that is wider than the column, so it has to scroll:

```python
MAPPING = {{'use1-az4': 'us-east-1b', 'use1-az2': 'us-east-1a', 'use1-az6': 'us-east-1d', 'apse1-az1': 'ap-southeast-1a', 'apse1-az2': 'ap-southeast-1b'}}
```

Inline, in every shape a model writes them: <span>a span</span> and<br>a break after it,
**bold**, *italic*, ***both***, ~~strike~~, `inline code`, H~2~O, x^2^, ==highlight==.

1. one
2. two, with `inline code`
3. three — see [the docs](https://example.invalid/docs)

> A quote, because a reply can have one.
"""

MARKDOWN_REPLY += MATH_REPLY

# A reply made of chart blocks. Each fence is a question about the example shop, so the
# numbers are the ones the engines return, and one of them is deliberately not a chart — a
# fence the renderer has to refuse is part of what a chart block is.
CHART_LINE = """{
  "dataset": "shop-orders-pg",
  "question": {
    "select": [
      {"expr": {"kind": "column", "name": "ordered_on"}, "as": "ordered_day"},
      {"expr": {"kind": "call", "fn": "sum", "args": [{"kind": "column", "name": "amount"}]},
       "as": "revenue"}
    ],
    "group": [1],
    "order": [{"expr": {"kind": "column", "name": "ordered_day"}}],
    "limit": 30
  },
  "viz": {"type": "line", "x": "ordered_day", "y": "revenue"}
}"""

# A panel is named by its own header; this reply is not a panel, so only this one carries a title,
# to show what a card with a name looks like.
CHART_BAR = """{
  "title": "Revenue by region",
  "dataset": "shop-orders-pg",
  "question": {
    "select": [
      {"expr": {"kind": "column", "name": "region"}, "as": "region"},
      {"expr": {"kind": "call", "fn": "sum", "args": [{"kind": "column", "name": "amount"}]},
       "as": "revenue"}
    ],
    "group": [1],
    "order": [{"expr": {"kind": "column", "name": "revenue"}, "desc": true}],
    "limit": 12
  },
  "viz": {"type": "bar", "x": "region", "y": "revenue"}
}"""

# Three numbers, written as one row: the fence says they share a line, and each of them is still
# its own card with its own answer.
CHART_ROW = """{
  "row": [
    {"span": 2,
     "dataset": "shop-orders-pg",
     "question": {"select": [{"expr": {"kind": "call", "fn": "count",
                                       "args": [{"kind": "column", "name": "order_id"}]},
                              "as": "orders"}]},
     "viz": {"type": "number"}},
    {"dataset": "shop-orders-pg",
     "question": {"select": [{"expr": {"kind": "call", "fn": "count_distinct",
                                       "args": [{"kind": "column", "name": "customer"}]},
                              "as": "customers"}]},
     "viz": {"type": "number"}},
    {"dataset": "shop-orders-pg",
     "question": {"select": [{"expr": {"kind": "call", "fn": "sum",
                                       "args": [{"kind": "column", "name": "quantity"}]},
                              "as": "units"}]},
     "viz": {"type": "number"}}
  ]
}"""

CHART_LINE = """{
  "dataset": "shop-orders-pg",
  "question": {
    "select": [
      {"expr": {"kind": "column", "name": "ordered_on"}, "as": "ordered_day"},
      {"expr": {"kind": "call", "fn": "sum", "args": [{"kind": "column", "name": "amount"}]},
       "as": "revenue"}
    ],
    "group": [1],
    "order": [{"expr": {"kind": "column", "name": "ordered_day"}}],
    "limit": 30
  },
  "viz": {"type": "line", "x": "ordered_day", "y": "revenue"}
}"""

# A panel is named by its own header; this reply is not a panel, so only this one carries a title,
# to show what a card with a name looks like.
CHART_BAR = """{
  "title": "Revenue by region",
  "dataset": "shop-orders-pg",
  "question": {
    "select": [
      {"expr": {"kind": "column", "name": "region"}, "as": "region"},
      {"expr": {"kind": "call", "fn": "sum", "args": [{"kind": "column", "name": "amount"}]},
       "as": "revenue"}
    ],
    "group": [1],
    "order": [{"expr": {"kind": "column", "name": "revenue"}, "desc": true}],
    "limit": 12
  },
  "viz": {"type": "bar", "x": "region", "y": "revenue"}
}"""

# Three numbers, written as three fences in a row: the reply does not ask for a layout, so the
# row is what consecutive small blocks do on their own.
CHART_ORDERS = """{
  "dataset": "shop-orders-pg",
  "question": {
    "select": [{"expr": {"kind": "call", "fn": "count",
                         "args": [{"kind": "column", "name": "order_id"}]}, "as": "orders"}]
  },
  "viz": {"type": "number"}
}"""

CHART_CUSTOMERS = """{
  "dataset": "shop-orders-pg",
  "question": {
    "select": [{"expr": {"kind": "call", "fn": "count_distinct",
                         "args": [{"kind": "column", "name": "customer"}]}, "as": "customers"}]
  },
  "viz": {"type": "number"}
}"""

# `span` is how many twelfths of the column the block takes, so this one is twice as wide as the
# two beside it and the row comes out exactly full.
CHART_QUANTITY = """{
  "span": 6,
  "dataset": "shop-orders-pg",
  "question": {
    "select": [{"expr": {"kind": "call", "fn": "sum",
                         "args": [{"kind": "column", "name": "quantity"}]}, "as": "units"}]
  },
  "viz": {"type": "number"}
}"""

CHART_TABLE = """{
  "dataset": "shop-orders-pg",
  "question": {
    "select": [
      {"expr": {"kind": "column", "name": "channel"}, "as": "channel"},
      {"expr": {"kind": "call", "fn": "count", "args": [{"kind": "column", "name": "order_id"}]},
       "as": "orders"}
    ],
    "group": [1],
    "order": [{"expr": {"kind": "column", "name": "orders"}, "desc": true}]
  }
}"""

# No `y`: a line without a value column is the mistake a model makes most often.
CHART_BROKEN = """{
  "dataset": "shop-orders-pg",
  "question": {"select": [{"expr": {"kind": "column", "name": "ordered_on"}, "as": "d"}]},
  "viz": {"type": "line", "x": "d"}
}"""

CHART_REPLY = f"""Every kind of block a chart fence can be, all asking the example shop.

Three numbers, side by side:

```chart
{CHART_ROW}
```

Revenue by day:

```chart
{CHART_LINE}
```

Where the money comes from:

```chart
{CHART_BAR}
```

Orders per channel, as the table it arrived as:

```chart
{CHART_TABLE}
```

And one that is not a chart, because a line needs something to plot:

```chart
{CHART_BROKEN}
```
"""

DIFF_REPLY = """
A diff, where the colour is the content:

```diff
- if (err != null) { throw err }
+ if (err) throw err;
```
"""

MARKDOWN_REPLY += DIFF_REPLY

# One tool call, split the way a real provider splits it: the name lands once, the
# arguments stream in pieces that only mean anything concatenated.
ASK_FRAGMENTS = [
    {
        'index': 0,
        'id': 'call_mock_ask',
        'type': 'function',
        'function': {'name': 'ask_user', 'arguments': ''},
    },
    {
        'index': 0,
        'function': {
            'arguments': '{"question":"Which dataset should this use?",'
            '"options":[{"label":"orders"},{"label":"events"}]}'
        },
    },
]

def this_turn_wants_a_call(messages):
    """Whether the next step of this turn is a call: the first step, or the one after a schema.

    A deferred tool is two steps — read the schema, then call it — and the step after the call
    is the answer. Anything else is the mock talking to itself.
    """
    results = this_turn_results(messages)
    if results == 0:
        return True
    if results == 1:
        last = next((m for m in reversed(messages) if m.get('role') == 'tool'), {})
        return 'parameters' in (last.get('content') or '')
    return False


def this_turn_results(messages):
    """How many tool results arrived since the last thing the person said.

    A deferred tool takes two steps — read the schema, then call it — and the answer comes on
    the third. Counting per turn is what keeps the mock from calling forever.
    """
    count = 0
    for message in reversed(messages):
        if message.get('role') == 'user':
            break
        if message.get('role') == 'tool':
            count += 1
    return count


def data_source_slug(messages):
    """The slug to call a data tool with: the first one `datasource_list` reported.

    A model does not invent a slug, it reads the list — and the list is the only place the
    answer exists, so a mock that hard-codes one is testing the hard-coded string rather than
    the tool. Reading the transcript is also the honest version of "the earlier turn told me".
    """
    for message in reversed(messages):
        if message.get('role') != 'tool':
            continue
        try:
            result = json.loads(message.get('content') or '{}')
        except json.JSONDecodeError:
            continue
        reached = result.get('dataSources') or []
        if reached:
            return reached[0].get('slug') or FALLBACK_DATA_SOURCE
    return FALLBACK_DATA_SOURCE


def transcript_problem(messages):
    """Why an endpoint would refuse this transcript, or None if it would not.

    These are the refusals a real vendor answers with 400, and each of them is a bug in
    the caller rather than in the request: a turn that says nothing, a result that answers
    a call nobody made, a call that is not a function object, and — in thinking mode — a
    call made by a turn that does not hand its working-out back.
    """
    made = set()
    for index, message in enumerate(messages):
        role = message.get('role')
        calls = message.get('tool_calls') or []
        if role == 'assistant':
            if not (message.get('content') or '') and not calls:
                return f'messages[{index}]: Invalid assistant message: content or tool_calls must be set'
            # The field, not its contents: a vendor in thinking mode accepts an empty
            # working-out and refuses a turn that leaves it out. Every assistant turn of a
            # request carrying tools has to hand one back, whether or not it called
            # anything, which is why the check is on presence rather than on truthiness.
            if THINKING and 'reasoning_content' not in message:
                return ('The `reasoning_content` in the thinking mode must be passed back '
                        'to the API.')
            for call in calls:
                if call.get('type') != 'function' or not call.get('id'):
                    return f'messages[{index}]: tool_calls entries must be function calls with an id'
                arguments = call.get('function', {}).get('arguments')
                if not isinstance(arguments, str):
                    return f'messages[{index}]: arguments must be a JSON string'
                try:
                    json.loads(arguments)
                except json.JSONDecodeError:
                    return f'messages[{index}]: arguments are not JSON: {arguments!r}'
                made.add(call['id'])
        elif role == 'tool':
            if message.get('tool_call_id') not in made:
                return f'messages[{index}]: tool result answers an unknown call'
    return None


class Handler(BaseHTTPRequestHandler):
    # Set by --trace: print what each request actually carried.
    trace = False
    delay = 0.12
    # The system prompt of the previous request, so the trace can say whether this one kept it.
    last_system = None
    last_system_len = 0

    def _json(self, payload, status=200):
        body = json.dumps(payload).encode()
        self.send_response(status)
        self.send_header('Content-Type', 'application/json')
        self.send_header('Content-Length', str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        if self.path.endswith('/models'):
            self._json({'data': [{'id': 'mock-small'}, {'id': 'mock-large'}]})
            return
        self._json({'error': 'nope'}, 404)

    def do_POST(self):
        length = int(self.headers.get('Content-Length', 0))
        body = json.loads(self.rfile.read(length) or b'{}')
        if not self.path.endswith('/chat/completions'):
            self._json({'error': 'nope'}, 404)
            return
        if not self.headers.get('Authorization', '').startswith('Bearer mock-'):
            self._json({'error': {'message': 'bad key'}}, 401)
            return

        # The transcript is checked the way a real endpoint checks it: a call must belong
        # to an assistant turn, that turn must not be empty, and every result must answer a
        # call that was made. Being strict here is the point — a mock that accepts anything
        # hides exactly the bugs the wire format exists to prevent.
        problem = transcript_problem(body.get('messages') or [])
        if problem:
            self._json({'error': {'message': problem, 'type': 'invalid_request_error'}}, 400)
            return

        self.send_response(200)
        self.send_header('Content-Type', 'text/event-stream')
        self.send_header('Cache-Control', 'no-cache')
        self.end_headers()

        # With tools on offer and no tool result yet, ask for one; once the result is in
        # the transcript, answer. That is a deterministic two-step run — three when the tool
        # has to be disclosed first, which is what a deferred catalogue costs.
        offers_tools = bool(body.get('tools'))
        messages = body.get('messages') or []
        has_tool_result = any(m.get('role') == 'tool' for m in messages)
        last_user = next((m.get('content', '') for m in reversed(messages)
                          if m.get('role') == 'user'), '')
        if THINKING:
            # The working-out arrives before anything is said, on its own channel.
            for piece in REASONING_PIECES:
                chunk = {'choices': [{'delta': {'reasoning_content': piece}}]}
                self.wfile.write(f'data: {json.dumps(chunk)}\n\n'.encode())
                self.wfile.flush()
                time.sleep(self.delay)
        messages = body.get('messages') or []
        system = (messages[0].get('content') or '') if messages else ''
        if self.trace:
            # `<role>:<content chars>/<working-out chars>`: the second number is what an
            # earlier turn should no longer be paying for.
            roles = [
                f"{m.get('role')}:{len(m.get('content') or '')}"
                f"/{len(m.get('reasoning_content') or '')}"
                for m in messages
            ]
            print(f'request: {len(messages)} messages -> {roles}', flush=True)
            # The system prompt is a cache prefix: it should be byte-identical on every step of a
            # conversation. `same`/`changed` is the whole assertion, and the tools line is what is
            # allowed to move — it must only ever grow at the end.
            state = 'same' if system == Handler.last_system else f'changed from {Handler.last_system_len}'
            print(f'  system: {state}', flush=True)
            Handler.last_system, Handler.last_system_len = system, len(system)
            offered = [tool.get('function', {}).get('name') for tool in (body.get('tools') or [])]
            print(f'  tools: {offered}', flush=True)
        if 'Summarise the conversation' in system:
            # A compaction: one answer, no tools, no reasoning — the text is the whole point.
            for start in range(0, len(SUMMARY_REPLY), 60):
                chunk = {'choices': [{'delta': {'content': SUMMARY_REPLY[start:start + 60]}}]}
                self.wfile.write(f'data: {json.dumps(chunk)}\n\n'.encode())
                self.wfile.flush()
                time.sleep(self.delay / 2)
        elif 'chart' in last_user:
            # The same fence in the same pieces: a chart arrives half written, so the block has
            # to look like a listing until the JSON is whole.
            for start in range(0, len(CHART_REPLY), 40):
                chunk = {'choices': [{'delta': {'content': CHART_REPLY[start:start + 40]}}]}
                self.wfile.write(f'data: {json.dumps(chunk)}\n\n'.encode())
                self.wfile.flush()
                time.sleep(self.delay / 2)
        elif 'markdown' in last_user:
            # A fence arrives in pieces like any other text, so the renderer has to cope
            # with an unclosed one for a while — which is what a live reply looks like.
            for start in range(0, len(MARKDOWN_REPLY), 40):
                chunk = {'choices': [{'delta': {'content': MARKDOWN_REPLY[start:start + 40]}}]}
                self.wfile.write(f'data: {json.dumps(chunk)}\n\n'.encode())
                self.wfile.flush()
                time.sleep(self.delay / 2)
        elif (offers_tools and last_user.lower().startswith('remember')
              and this_turn_wants_a_call(messages)):
            # The deferred catalogue, played honestly: a tool whose schema is not in the request
            # has to be read first, and one that is already resident is called directly. The
            # mock reads the same `tools` array a model does.
            offered = {tool.get('function', {}).get('name') for tool in (body.get('tools') or [])}
            if 'memory_put' in offered:
                note = last_user.split(' ', 2)[-1].strip() or 'Something worth keeping.'
                call = {'name': 'memory_put', 'arguments': json.dumps({'content': note})}
            else:
                call = {'name': 'tool_schema', 'arguments': json.dumps({'name': 'memory_put'})}
            fragment = {
                'index': 0,
                'id': 'call_mock_' + call['name'],
                'type': 'function',
                'function': call,
            }
            chunk = {'choices': [{'delta': {'tool_calls': [fragment]}}]}
            self.wfile.write(f'data: {json.dumps(chunk)}\n\n'.encode())
            self.wfile.flush()
            time.sleep(self.delay)
        elif offers_tools and last_user.lower().startswith('loop'):
            # A model that keeps reaching for a tool and never answers: the thing a step budget is
            # for. It calls the same tool every step, so the turn ends where the budget is.
            offered = {tool.get('function', {}).get('name') for tool in (body.get('tools') or [])}
            call = ({'name': 'dataset_list', 'arguments': '{}'} if 'dataset_list' in offered
                    else {'name': 'tool_schema', 'arguments': json.dumps({'name': 'dataset_list'})})
            fragment = {
                'index': 0,
                'id': 'call_mock_' + call['name'],
                'type': 'function',
                'function': call,
            }
            chunk = {'choices': [{'delta': {'tool_calls': [fragment]}}]}
            self.wfile.write(f'data: {json.dumps(chunk)}\n\n'.encode())
            self.wfile.flush()
            time.sleep(self.delay / 2)
        elif (offers_tools and last_user.lower().startswith('page ')
              and this_turn_wants_a_call(messages)):
            # "page <title>" is a run writing a page: the deferred catalogue costs the schema call
            # first, and the write is the same service the editor uses.
            title = last_user[5:].strip() or 'Untitled page'
            offered = {tool.get('function', {}).get('name') for tool in (body.get('tools') or [])}
            if 'document_write' in offered:
                # A model usually says what it is about to do before doing it, which is how one
                # turn comes to have several pieces of text — the shape the client has to keep
                # apart.
                for piece in ['Writing the page. ']:
                    chunk = {'choices': [{'delta': {'content': piece}}]}
                    self.wfile.write(f'data: {json.dumps(chunk)}\n\n'.encode())
                    self.wfile.flush()
                    time.sleep(self.delay)
                call = {'name': 'document_write', 'arguments': json.dumps({
                    'title': title,
                    'body': '# %s\n\nWritten by a run, through a tool.\n' % title,
                })}
            else:
                call = {'name': 'tool_schema', 'arguments': json.dumps({'name': 'document_write'})}
            fragment = {
                'index': 0,
                'id': 'call_mock_' + call['name'],
                'type': 'function',
                'function': call,
            }
            chunk = {'choices': [{'delta': {'tool_calls': [fragment]}}]}
            self.wfile.write(f'data: {json.dumps(chunk)}\n\n'.encode())
            self.wfile.flush()
            time.sleep(self.delay)
        elif (offers_tools and last_user.lower().startswith('edit ')
              and this_turn_wants_a_call(messages)):
            # "edit <slug>|<find>|<replace>": the surgical tool, written out rather than guessed,
            # so the smoke test can say exactly what a replacement should do.
            parts = last_user[5:].split('|')
            slug = parts[0].strip()
            find = parts[1] if len(parts) > 1 else ''
            replacement = parts[2] if len(parts) > 2 else ''
            offered = {tool.get('function', {}).get('name') for tool in (body.get('tools') or [])}
            if 'document_edit' in offered:
                call = {'name': 'document_edit', 'arguments': json.dumps({
                    'slug': slug, 'find': find, 'replace': replacement})}
            else:
                call = {'name': 'tool_schema', 'arguments': json.dumps({'name': 'document_edit'})}
            fragment = {
                'index': 0,
                'id': 'call_mock_' + call['name'],
                'type': 'function',
                'function': call,
            }
            chunk = {'choices': [{'delta': {'tool_calls': [fragment]}}]}
            self.wfile.write(f'data: {json.dumps(chunk)}\n\n'.encode())
            self.wfile.flush()
            time.sleep(self.delay)
        elif (offers_tools and last_user.lower().startswith('insert ')
              and this_turn_wants_a_call(messages)):
            # "insert <slug>|<after>|<text>": an empty anchor is the end of the page, which is the
            # other half of the tool and the half a model reaches for most.
            parts = last_user[7:].split('|')
            slug = parts[0].strip()
            after = parts[1] if len(parts) > 1 else ''
            text = '|'.join(parts[2:]) if len(parts) > 2 else ''
            args = {'slug': slug, 'text': text}
            if after.strip():
                args['after'] = after
            offered = {tool.get('function', {}).get('name') for tool in (body.get('tools') or [])}
            if 'document_insert' in offered:
                call = {'name': 'document_insert', 'arguments': json.dumps(args)}
            else:
                call = {'name': 'tool_schema', 'arguments': json.dumps({'name': 'document_insert'})}
            fragment = {
                'index': 0,
                'id': 'call_mock_' + call['name'],
                'type': 'function',
                'function': call,
            }
            chunk = {'choices': [{'delta': {'tool_calls': [fragment]}}]}
            self.wfile.write(f'data: {json.dumps(chunk)}\n\n'.encode())
            self.wfile.flush()
            time.sleep(self.delay)
        elif (offers_tools and last_user.lower().startswith('db ')
              and this_turn_wants_a_call(messages)):
            # A statement somebody typed after "db": the model would write its own, and this is
            # the one place it has to be a real tool call rather than a sentence about data.
            sql = last_user[3:].strip() or 'select 1 as n'
            offered = {tool.get('function', {}).get('name') for tool in (body.get('tools') or [])}
            if 'datasource_query' in offered:
                call = {'name': 'datasource_query',
                        'arguments': json.dumps({'datasource': data_source_slug(messages),
                                                 'sql': sql})}
            else:
                call = {'name': 'tool_schema', 'arguments': json.dumps({'name': 'datasource_query'})}
            fragment = {
                'index': 0,
                'id': 'call_mock_' + call['name'],
                'type': 'function',
                'function': call,
            }
            chunk = {'choices': [{'delta': {'tool_calls': [fragment]}}]}
            self.wfile.write(f'data: {json.dumps(chunk)}\n\n'.encode())
            self.wfile.flush()
            time.sleep(self.delay)
        elif (offers_tools and last_user.lower().startswith('sources')
              and this_turn_wants_a_call(messages)):
            # "sources" is what a run does first: find out what it may reach.
            offered = {tool.get('function', {}).get('name') for tool in (body.get('tools') or [])}
            call = ({'name': 'datasource_list', 'arguments': '{}'} if 'datasource_list' in offered
                    else {'name': 'tool_schema', 'arguments': json.dumps({'name': 'datasource_list'})})
            fragment = {
                'index': 0,
                'id': 'call_mock_' + call['name'],
                'type': 'function',
                'function': call,
            }
            chunk = {'choices': [{'delta': {'tool_calls': [fragment]}}]}
            self.wfile.write(f'data: {json.dumps(chunk)}\n\n'.encode())
            self.wfile.flush()
            time.sleep(self.delay)
        elif (offers_tools and last_user.lower().startswith('schema')
              and this_turn_wants_a_call(messages)):
            # "schema" lists the tables, "schema <table>" describes one. The arguments are
            # deferred like every domain tool's, so the first step of a turn is the read.
            table = last_user[6:].strip()
            offered = {tool.get('function', {}).get('name') for tool in (body.get('tools') or [])}
            if 'datasource_schema' in offered:
                call = {'name': 'datasource_schema',
                        'arguments': json.dumps({'datasource': data_source_slug(messages),
                                                 'table': table})}
            else:
                call = {'name': 'tool_schema', 'arguments': json.dumps({'name': 'datasource_schema'})}
            fragment = {
                'index': 0,
                'id': 'call_mock_' + call['name'],
                'type': 'function',
                'function': call,
            }
            chunk = {'choices': [{'delta': {'tool_calls': [fragment]}}]}
            self.wfile.write(f'data: {json.dumps(chunk)}\n\n'.encode())
            self.wfile.flush()
            time.sleep(self.delay)
        elif offers_tools and not has_tool_result and last_user.lower().startswith('ask'):
            for fragment in ASK_FRAGMENTS:
                chunk = {'choices': [{'delta': {'tool_calls': [fragment]}}]}
                self.wfile.write(f'data: {json.dumps(chunk)}\n\n'.encode())
                self.wfile.flush()
                time.sleep(self.delay)
        else:
            for index, piece in enumerate(PIECES):
                chunk = {'choices': [{'delta': {'content': piece}}]}
                self.wfile.write(f'data: {json.dumps(chunk)}\n\n'.encode())
                self.wfile.flush()
                if index < len(PIECES) - 1:
                    time.sleep(self.delay)

        # What a vendor reports at the end of a stream: whole numbers for the turn, with the
        # cached part broken out — it is part of prompt_tokens, not in addition to it.
        usage = {
            'choices': [],
            'usage': {
                'prompt_tokens': 1280,
                'completion_tokens': 42,
                'total_tokens': 1322,
                'prompt_tokens_details': {'cached_tokens': 896},
            },
        }
        self.wfile.write(f'data: {json.dumps(usage)}\n\n'.encode())
        self.wfile.write(b'data: [DONE]\n\n')
        self.wfile.flush()

    def log_message(self, *args):
        pass


def main():
    global THINKING, FALLBACK_DATA_SOURCE
    parser = argparse.ArgumentParser()
    parser.add_argument('--port', type=int, default=9911)
    parser.add_argument('--delay', type=float, default=0.12)
    parser.add_argument('--trace', action='store_true', help='print every request it receives')
    parser.add_argument('--thinking', action='store_true',
                        help='stream reasoning_content and require it back on a calling turn')
    parser.add_argument('--datasource', default=FALLBACK_DATA_SOURCE,
                        help='slug used when the conversation never called datasource_list')
    args = parser.parse_args()
    Handler.delay = args.delay
    Handler.trace = args.trace
    THINKING = args.thinking
    FALLBACK_DATA_SOURCE = args.datasource
    print(f'mock upstream on http://127.0.0.1:{args.port}/v1 '
          f'(delay {args.delay}s, thinking {THINKING})', flush=True)
    ThreadingHTTPServer(('127.0.0.1', args.port), Handler).serve_forever()


if __name__ == '__main__':
    main()
