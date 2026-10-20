"""A stand-in for an OpenAI-compatible endpoint.

It streams with a deliberate pause between chunks: without one the whole reply
lands in a few milliseconds and the workbench's streaming is invisible, which
made it read as a single-shot response. The final chunk carries `usage`, the way
real vendor streams do, so the client has something to test against.

    python3 server/test/mock_openai.py [--port 9911] [--delay 0.12]

Endpoints: GET {base}/models, POST {base}/chat/completions.
Any key starting with `mock-` is accepted; anything else is a 401.
"""

import argparse
import json
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

PIECES = ['Hello', ' from', ' the', ' mock', ' endpoint', '.']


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

        self.send_response(200)
        self.send_header('Content-Type', 'text/event-stream')
        self.send_header('Cache-Control', 'no-cache')
        self.end_headers()

        for index, piece in enumerate(PIECES):
            chunk = {'choices': [{'delta': {'content': piece}}]}
            self.wfile.write(f'data: {json.dumps(chunk)}\n\n'.encode())
            self.wfile.flush()
            if index < len(PIECES) - 1:
                time.sleep(self.delay)

        usage = {
            'choices': [],
            'usage': {'prompt_tokens': 18, 'completion_tokens': 7, 'total_tokens': 25},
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
    args = parser.parse_args()
    Handler.delay = args.delay
    print(f'mock upstream on http://127.0.0.1:{args.port}/v1 (delay {args.delay}s)', flush=True)
    ThreadingHTTPServer(('127.0.0.1', args.port), Handler).serve_forever()


if __name__ == '__main__':
    main()
