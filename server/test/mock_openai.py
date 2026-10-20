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

PIECES = ['Hello', ' from', ' the', ' mock', ' endpoint', '.']

THINKING = False
REASONING_PIECES = ['The user wants me to call a tool. ', 'I will pick the one that fits. ']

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
    delay = 0.12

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
        if 'markdown' in last_user:
            # A fence arrives in pieces like any other text, so the renderer has to cope
            # with an unclosed one for a while — which is what a live reply looks like.
            for start in range(0, len(MARKDOWN_REPLY), 40):
                chunk = {'choices': [{'delta': {'content': MARKDOWN_REPLY[start:start + 40]}}]}
                self.wfile.write(f'data: {json.dumps(chunk)}\n\n'.encode())
                self.wfile.flush()
                time.sleep(self.delay / 2)
        elif offers_tools and not has_tool_result and 'ask' in last_user:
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
    parser = argparse.ArgumentParser()
    parser.add_argument('--port', type=int, default=9911)
    parser.add_argument('--delay', type=float, default=0.12)
    parser.add_argument('--thinking', action='store_true',
                        help='stream reasoning_content and require it back on a calling turn')
    args = parser.parse_args()
    Handler.delay = args.delay
    global THINKING
    THINKING = args.thinking
    print(f'mock upstream on http://127.0.0.1:{args.port}/v1 '
          f'(delay {args.delay}s, thinking {THINKING})', flush=True)
    ThreadingHTTPServer(('127.0.0.1', args.port), Handler).serve_forever()


if __name__ == '__main__':
    main()
