# telegram-notify

One-shot push notifications to Telegram from the command line. One Go binary,
no bot server.

`telegram-notify` is only a communication module: it does not schedule, repeat,
poll, or keep a daemon running. Cron, launchd, systemd timers, CI, or another
tool decide *when*; `telegram-notify` sends *now* to a configured account. Every
send is logged in a local sqlite database and can be retried.

## Install

### Homebrew

```bash
brew install martins6/tap/telegram-notify
```

### Install script

```bash
curl -fsSL https://raw.githubusercontent.com/Martins6/telegram-notify/main/install.sh | bash
```

Installs the latest release into `~/.local/bin`.

### Go

```bash
go install github.com/Martins6/telegram-notify@latest
```

## Usage

```bash
telegram-notify "build failed"          # send to the default account
telegram-notify work "deploy is live"   # first arg: account, second: message
```

| Command | What it does |
| --- | --- |
| `telegram-notify MESSAGE` | Send `MESSAGE` to the default account |
| `telegram-notify ACCOUNT MESSAGE` | Send `MESSAGE` to `ACCOUNT` |
| `telegram-notify accounts` | List configured accounts: name, `chat_id`, source (`toml`, `env`, or `toml+env`) and which one is default. Tokens are never printed in full, only as `123456:***` |
| `telegram-notify log [--limit N] [--status pending\|sent\|failed] [--json]` | Print the send history from sqlite, newest first (default limit 20) |
| `telegram-notify retry [ID]` | Re-send failed and pending rows. With no `ID`, retries all of them. Exits `1` if any retry still fails |
| `telegram-notify config path` | Print the config directory, config file path, and database path |
| `telegram-notify version` | Print version and build information |

### Exit codes

| Code | Meaning |
| --- | --- |
| `0` | The message was sent, or the command succeeded |
| `1` | Failed send, usage error, or bad config |

A failed send is still recorded in sqlite with status `failed`, so `retry` can
pick it up later.

## Setup

1. In Telegram, message [@BotFather](https://t.me/BotFather) and run `/newbot`
   (or `/mybots` → API Token to reuse an existing bot). Copy the token.
2. Send any message to your bot. For a group or channel, add the bot to it and
   send a message there.
3. Find the chat id:

   ```bash
   curl -s "https://api.telegram.org/bot<TOKEN>/getUpdates" | python3 -m json.tool
   ```

   Look for `message.chat.id`. You can also open
   `https://api.telegram.org/bot<TOKEN>/getUpdates` in a browser. Group and
   channel ids are negative numbers — quote them in TOML.
4. Create the config directory and `config.toml` (see below), or export the
   environment variables in your shell profile.
5. Send a test message and check the log:

   ```bash
   telegram-notify "hello"
   telegram-notify log
   ```

## Configuration

Configuration has two layers. Shell environment variables win over the config
file, field by field.

### Config file

Default location: `~/.telegram-notify/config.toml` (override the directory with
`TELEGRAM_NOTIFY_HOME`).

```toml
default_account = "default"

[accounts.default]
token = "123456:ABC-DEF..."
chat_id = 8347582793        # string or integer both accepted

[accounts.work]
token = "<another bot token>"
chat_id = "-1001234567890"  # groups/channels use negative ids, quote them
```

- `chat_id` accepts a string or an integer; quote negative group/channel ids.
- Unknown keys are rejected with an error.
- The file holds bot tokens: restrict it with
  `chmod 600 ~/.telegram-notify/config.toml` and never commit it.

### Environment variables

Environment variables override the file and can also define accounts that do
not exist in `config.toml` at all.

| Variable | Purpose |
| --- | --- |
| `TELEGRAM_NOTIFY_DEFAULT_ACCOUNT` | Default account name. Falls back to `default_account` in TOML, then to `default` |
| `TELEGRAM_NOTIFY_<ACCOUNT>_TOKEN` | Bot token for `<ACCOUNT>` |
| `TELEGRAM_NOTIFY_<ACCOUNT>_CHAT_ID` | Target chat id for `<ACCOUNT>` |
| `TELEGRAM_NOTIFY_HOME` | Override the config directory (`~/.telegram-notify`) |
| `TELEGRAM_NOTIFY_DB` | Override the sqlite path (`~/.telegram-notify/notifications.db`) |

`<ACCOUNT>` is the account name uppercased with every non-alphanumeric
character replaced by `_`: `work-alerts` becomes
`TELEGRAM_NOTIFY_WORK_ALERTS_TOKEN`. Accounts defined only through the
environment are named lowercase after that normalization (`work_alerts` in the
example above).

Overrides are per field: you can set only `TELEGRAM_NOTIFY_WORK_CHAT_ID` in the
shell and keep the token from `config.toml`. `telegram-notify accounts` shows
`toml+env` for accounts that mix both sources.

## Storage

Every send is recorded in sqlite at `~/.telegram-notify/notifications.db`
(override with `TELEGRAM_NOTIFY_DB`). Tokens are never written to the database.

Table `notifications`: `id` (INTEGER PK AUTOINCREMENT), `account`, `chat_id`,
`message`, `status` (`pending` | `sent` | `failed`), `attempts`,
`telegram_message_id`, `error`, `created_at`, `updated_at`, `sent_at` — plus an
index on `status`. Timestamps are UTC RFC3339.

| Status | Meaning |
| --- | --- |
| `pending` | Inserted but never resolved (for example, a crash mid-send). Pending rows are flushed automatically before the next send |
| `failed` | The attempt returned an error. Only an explicit `retry` re-sends it, so a transient outage cannot double-send something that looks like a success |
| `sent` | Delivered, stored with the Telegram `telegram_message_id` |

## Limits and pitfalls

- **Message length:** Telegram allows up to 4096 characters per message. Longer
  messages are rejected; `telegram-notify` does not split them automatically.
- **Rate limits:** Telegram allows roughly 1 message per second to the same
  chat and about 30 messages per second overall for a bot. On `429` the CLI
  surfaces the error together with the `retry_after` hint from Telegram.
- **Timeouts:** each send has a 10 second HTTP timeout. A request that times out
  is recorded as `failed`, so a later `retry` could duplicate the message in
  that rare case.
- **Secrets:** keep `config.toml` at `chmod 600`, prefer environment variables
  in shared machines or CI, and never commit tokens.
- **Leaked token:** if a token ever landed in shell history or a log, run
  `/revoke` in @BotFather and issue a new one.

## OpenCode plugin

The repository also ships an OpenCode V2 server plugin — `opencode-plugin/index.ts`,
exported through the root `package.json`. It registers two tools that shell out
to the CLI:

| Tool | What it does |
| --- | --- |
| `telegram_notify` | Send `message` (optional `account`) through `telegram-notify` |
| `telegram_notify_accounts` | List configured accounts |

Install it straight from GitHub (needs OpenCode V2 and `telegram-notify` on `PATH`):

```bash
opencode plugin add github:Martins6/telegram-notify
opencode plugin list   # shows telegram-notify
```

The bare `github:` spec stays on the commit it installed. To follow `main`, add
the branch: `opencode plugin add 'github:Martins6/telegram-notify#main'`.
Remove it with `opencode plugin remove github:Martins6/telegram-notify` and
update package plugins with `opencode plugin update`.

Point at a non-PATH binary with the `binary` option in `opencode.json(c)`:

```jsonc
{
  "$schema": "https://opencode.ai/config.json",
  "plugins": [
    { "package": "github:Martins6/telegram-notify", "options": { "binary": "/opt/homebrew/bin/telegram-notify" } }
  ],
}
```

Each tool call runs `telegram-notify [account] <message>` with a 20 second
timeout, and returns the CLI output (the `sent id=… message_id=…` line, or the
error text) as the tool result.

## Development

```bash
gofmt -w .
go vet ./...
go test ./...
go build -o telegram-notify .
```

See [AGENTS.md](AGENTS.md) for repository conventions and
[skills/telegram-notify/SKILL.md](skills/telegram-notify/SKILL.md) for the skill.

## License

MIT. See [LICENSE](LICENSE).
