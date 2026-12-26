# Repository guide

`telegram-notify` is a one-shot Telegram push-notification CLI. It is a
communication module only: no scheduling, recurrence, daemon, bot server, or
polling. Every send is logged in sqlite and can be retried.

## Layout

```text
main.go                    Entry point
cmd/                       Cobra commands (send, accounts, log, retry, config, version)
internal/config/           TOML + environment config, account resolution, redaction
internal/store/            sqlite schema and notification rows
internal/telegram/         Telegram Bot API client (sendMessage only)
internal/notify/           Send flow: record, flush pending, call API, update status
internal/version/          Build metadata (version, commit, date)
skills/telegram-notify/    Installable skill
opencode-plugin/           OpenCode V2 server plugin (tools telegram_notify, telegram_notify_accounts)
package.json               Exports opencode-plugin/index.ts so `opencode plugin add github:Martins6/telegram-notify` works
scripts/                   Release and install helpers
.github/workflows/         CI and release automation
```

## Conventions

- Go with [cobra](https://github.com/spf13/cobra) for the CLI. Keep flag names
  and output stable; both README and the skill document them.
- Binary and module name: `telegram-notify` /
  `github.com/Martins6/telegram-notify`.
- Tokens are secrets: never log them, never store them in sqlite, and redact
  them in output as `123456:***` (see `config.RedactToken`).
- Config precedence is env over TOML, per field. Unknown TOML keys are an
  error. `chat_id` accepts a string or an integer in TOML.
- Exit codes: `0` on success (including a successful command), `1` on failed
  send, usage error, or bad config.
- Status semantics: `pending` (inserted, unresolved), `sent` (delivered, with
  Telegram message id), `failed` (attempt errored; only explicit `retry`
  re-sends). Pending rows are flushed before the next send.
- Timestamps are UTC RFC3339.
- The Telegram client has a 10s HTTP timeout. Message length limit is 4096
  characters with no auto-split; 429 responses carry the retry-after hint.

## Tasks and tests

- Work items are tracked in sbeads.
- Run tests with:

  ```bash
  go test ./...
  ```

## Development

```bash
gofmt -w .
go vet ./...
go test ./...
go build -o telegram-notify .
```

Keep `README.md` and `skills/telegram-notify/SKILL.md` in sync with the CLI
surface. Do not document flags or commands that do not exist.
