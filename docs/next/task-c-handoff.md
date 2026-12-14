# Task C: Alice refusals and progress watchdog

Worktree: `C:/Projects/qb-wt/refusal`, branch `next-refusal`.

- `internal/bridge/refusal.go`: default Russian refusal markers, bounded accumulation of the first sentence (320 Unicode characters), delta/cumulative chunks. Decide at sentence end, final response, or limit. Ignore markers echoed from the question and device capability/availability errors. Preserve TtsSpeak protection and remember unsafe directives across chunks.
- Refusal fallback immediately starts the existing deferred progress/keepalive and cancels the cloud execution before waiting for LLM, including when optional delayed local progress is disabled.
- `internal/bridge/progress_watchdog.go`: release final response if placeholder synthesis does not complete within `local_progress.watchdog_ms` (default 4000, range 100..10000). Existing TtsGenerate retries remain; failure/exhaustion cannot hold the final indefinitely. Retire all placeholder ids/streams and suppress their late audio; final TtsGenerate uses a fresh id. Event: `native_progress_watchdog`, no query text.
- New tests: `refusal_window_test.go`, `progress_watchdog_test.go`, `cmd/quasar-bridge/config_progress_watchdog_test.go`; existing fallback tests accept silent progress and final streaming response. Default config example updated.

Validation:
- `go test ./internal/bridge -skip TestNativeSpeechOmitsURLsAndKeepsAnswer -count=1`: pass.
- Refusal/progress/slow-local/device-error tests, repeated 10 times: pass.
- Targeted cmd configuration/default-example tests: pass.
- `go build ./...` and `go vet ./internal/bridge ./cmd/quasar-bridge`: pass.
- Full `go test ./internal/...`: known bridge speech test fails; additional Windows-specific failures in chatgpt, journal, update (protected credentials, Unix permissions, symlink privileges, service scripts). Outside this task.
- `-race` unavailable: CGO is disabled in this Go environment.
- Go PATH: `C:/Program Files/Go/bin`; isolated GOCACHE: `%TEMP%/qb-refusal-go-cache` (default cache unreadable in sandbox).

Commit could not be created: `git add -- <explicit task files>` failed because sandbox cannot create `C:/Projects/quasar-bridge/.git/worktrees/refusal/index.lock`. No staged changes from this task, no deployment or push. Suggested commit message:

```text
Fix streamed Alice refusals and bound progress synthesis waits

Co-Authored-By: GPT
```

Live Station playback and cloud TTS outage recovery still require a physical check. Final speech still depends on Yandex TTS availability; watchdog bounds waiting, but cannot guarantee cloud speech delivery.

Shared memory update belongs in `C:/Users/lab/claude-shared/memory/project_yandex_mini_root.md`. This session can only write inside the worktree and temporary directories; this handoff is kept here for Claude to transfer to project memory.
