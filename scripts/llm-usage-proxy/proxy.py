#!/usr/bin/env python3
"""Logging pass-through proxy for OpenAI-compatible chat/completions endpoints.

Prints one line per model call: model, status, input/output tokens (from the response
`usage`), elapsed ms. Never logs prompts, answers or keys. Use to measure the real
token cost of one bridge question:

  python proxy.py https://api.anthropic.com/v1 18080
  # then run the bridge with llm_base_url http://127.0.0.1:18080
  # (the upstream argument is the full base URL the bridge would otherwise use)
"""
import http.server, json, sys, time, urllib.request, urllib.error

UPSTREAM = sys.argv[1].rstrip("/")
PORT = int(sys.argv[2]) if len(sys.argv) > 2 else 18080
calls = []


class H(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("Content-Length", 0)))
        try:
            parsed = json.loads(body)
            model = parsed.get("model", "?")
            tools_chars = len(json.dumps(parsed.get("tools", []), ensure_ascii=False))
            msgs = parsed.get("messages", [])
            sys_chars = sum(len(str(m.get("content", ""))) for m in msgs if m.get("role") == "system")
            rest_chars = sum(len(str(m.get("content", ""))) for m in msgs if m.get("role") != "system")
        except Exception:
            model, tools_chars, sys_chars, rest_chars = "?", 0, 0, 0
        req = urllib.request.Request(UPSTREAM + self.path.split("?")[0], data=body, method="POST")
        for k in ("Authorization", "Content-Type", "x-api-key", "anthropic-version", "x-goog-api-key"):
            if self.headers.get(k):
                req.add_header(k, self.headers[k])
        t = time.time()
        try:
            r = urllib.request.urlopen(req, timeout=120)
            status, data = r.status, r.read()
        except urllib.error.HTTPError as e:
            status, data = e.code, e.read()
        ms = int((time.time() - t) * 1000)
        try:
            u = json.loads(data).get("usage") or {}
        except Exception:
            u = {}
        pin = u.get("prompt_tokens", u.get("input_tokens", 0))
        pout = u.get("completion_tokens", u.get("output_tokens", 0))
        calls.append((pin, pout))
        print(f"call {len(calls)} model={model} status={status} in={pin} out={pout} ms={ms} chars: tools={tools_chars} system={sys_chars} other={rest_chars}", flush=True)
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        if self.path == "/summary":
            out = json.dumps({"calls": len(calls), "in": sum(c[0] for c in calls), "out": sum(c[1] for c in calls)}).encode()
            self.send_response(200); self.send_header("Content-Length", str(len(out))); self.end_headers(); self.wfile.write(out)
        elif self.path == "/reset":
            calls.clear(); self.send_response(204); self.end_headers()


if __name__ == "__main__":
    http.server.ThreadingHTTPServer(("127.0.0.1", PORT), H).serve_forever()
