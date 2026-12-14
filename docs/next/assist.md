# Assist HA

`internal/assist` calls `conversation.process` through the same `home.MCP`
instance as the home controller. No extra token or endpoint is introduced.
The response contract follows the [HA Conversation API](https://contributors.home-assistant.io/core/internals/conversation-api/).

Assist is disabled by default. Enable it with `QUASAR_HOME_MCP_URL` already
configured and add static patterns to the existing ordered `routing.rules`:

```json
{
  "assist": {
    "enabled": true,
    "timeout_ms": 3000,
    "agent_id": "homeassistant",
    "language": "ru"
  },
  "routing": {
    "rules": [
      {
        "name": "home_questions",
        "route": "assist",
        "match": {"regex": "^(есть ли горячая вода|какая температура дома)"}
      }
    ]
  }
}
```

Explicit `rules` replaces the shipped rule list: insert Assist rules before
broader matches in your own configuration. No Assist patterns are shipped.
Normal commands can keep their Yandex rules. Assist is accepted only in static
rules, never as a classifier result, default route or classifier error route.
With Assist disabled, an explicit Assist rule uses the existing LLM path.
Changes to `assist` require restart; routing rules retain existing reload support.

The fixed default agent is `homeassistant`, language `ru`, timeout 3000 ms;
zero/omitted timeout selects the default. Valid explicit timeouts are 1–60000 ms.
`action_done` and `query_answer` with plain speech produce a matched reply.
Only `error` with `data.code=no_intent_match` invokes the existing LLM fallback.
Malformed responses, other HA errors, transport failures and timeouts return
failure without another execution attempt. Speech text never determines status.

Conversation IDs are scoped by the existing anonymous `device_id` context key,
initialized independently and updated from HA responses. Turns from one speaker
are serialized within the timeout budget. Idle conversations expire after 30
minutes, with at most 1024 entries in RAM. A missing speaker key fails locally.
No input text, tool result or raw transport error is logged by this layer.

Deployment and physical voice validation remain separate work. No live HA/NAS
configuration is changed by this patch.

## Handoff, lab, 2026-12-14

Implemented on the isolated `next-assist` worktree at
`C:\Projects\qb-wt\assist` for merging into `bridge-next`.
New implementation/tests: `internal/assist/client*.go`,
`internal/bridge/assist*.go`, `cmd/quasar-bridge/assist*.go`.
Existing-file changes are limited to config/wiring, routing/dispatch,
one native error-reply condition, and the README code map.

Validation: `go build ./...`, `go vet ./internal/assist ./internal/bridge
./cmd/quasar-bridge`, Assist CLI/config tests, and full Assist/bridge tests
excluding `TestNativeSpeechOmitsURLsAndKeepsAnswer` pass. The full
`go test ./internal/...` run also reports Windows-specific failures in unchanged
`internal/chatgpt`, `internal/journal`, and `internal/update` (credential storage,
Unix permissions, symlink privileges and service/process operations).

Remaining: merge, configure question patterns/custom sentences and validate a
physical speaker. Deployment was not performed. The shared project-memory file
`C:\Users\lab\claude-shared\memory\project_yandex_mini_root.md` is outside
this session's writable roots; this handoff remains in the repository for Claude.
Push is intentionally omitted as requested.
