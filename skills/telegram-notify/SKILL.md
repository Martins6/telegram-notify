---
name: telegram-notify
description: Send one-shot Telegram notifications, alerts, and messages to the user from an agent, cron job, script, or CLI with the telegram-notify binary. Use when a task needs to notify someone on Telegram, including first-time setup, multi-account sending, checking delivery in the log, and retrying failed sends.
---

# telegram-notify

Use the `telegram-notify` CLI to push a message to Telegram through the Bot API.
It sends one message and exits — it does not schedule, repeat, poll, or run a
bot server. Schedule it with cron, launchd, systemd timers, or CI.

Every send is recorded in a local sqlite database, so delivery can be verified
with `log` and failed sends can be re-sent with `retry`.

In OpenCode V2 the plugin shipped in this repository exposes the same thing as
the tools `telegram_notify` and `telegram_notify_accounts` (install with
`opencode plugin add github:Martins6/telegram-notify`). When those tools exist,
prefer them; otherwise use the CLI below.

## Check the CLI

```bash
telegram-notify version
```

If it is missing, install it:

```bash
# Homebrew
brew install martins6/tap/telegram-notify

# Or with Go
go install github.com/Martins6/telegram-notify@latest

# Or the install script (installs the latest release into ~/.local/bin)
curl -fsSL https://raw.githubusercontent.com/Martins6/telegram-notify/main/install.sh | bash
```

## Quick start

```bash
telegram-notify "build failed"          # sends to the default account
telegram-notify work "deploy is live"   # sends to the "work" account
telegram-notify accounts                 # what is configured
telegram-notify log                      # recent sends, newest first
```

The first positional argument is the account name only when two arguments are
given: `ACCOUNT MESSAGE`. With a single argument it is the message, sent to the
default account.

## Command surface

| Command | Purpose |
| --- | --- |
| `telegram-notify MESSAGE` | Send `MESSAGE` to the default account |
| `telegram-notify ACCOUNT MESSAGE` | Send `MESSAGE` to `ACCOUNT` |
| `telegram-notify accounts` | List accounts: name, chat id, source (`toml`, `env`, `toml+env`) and the default. Tokens are redacted as `123456:***` |
| `telegram-notify log [--limit N] [--status pending\|sent\|failed] [--json]` | Read history from sqlite, newest first. Default limit 20 |
| `telegram-notify retry [ID]` | Re-send a row by ID, or all failed and pending rows when no ID is given. Exits 1 if any retry still fails |
| `telegram-notify config path` | Print config dir, config file, and database path |
| `telegram-notify version` | Print version and build info |

Exit codes: `0` when the message was sent (or the command succeeded), `1`
otherwise (failed send, usage error, bad config). A failed send is still stored
with status `failed` so `retry` can pick it up.

## First-time setup

1. Ask the user to message @BotFather in Telegram, run `/newbot` (or `/mybots`
   → API Token to reuse a bot), and share the token. Do not echo the token back
   in plain text.
2. Have them send any message to the bot, or add it to a group/channel and send
   a message there.
3. Read the chat id:

   ```bash
   curl -s "https://api.telegram.org/bot<TOKEN>/getUpdates" | python3 -m json.tool
   ```

   The value is at `message.chat.id` (or open
   `https://api.telegram.org/bot<TOKEN>/getUpdates` in a browser). Group and
   channel ids are negative — quote them in TOML.
4. Write `~/.telegram-notify/config.toml` with `chmod 600`, or export env vars:

   ```toml
   default_account = "default"

   [accounts.default]
   token = "123456:ABC-DEF..."
   chat_id = 8347582793        # string or integer accepted

   [accounts.work]
   token = "<another bot token>"
   chat_id = "-1001234567890"  # groups/channels are negative: quote them
   ```

5. Verify:

   ```bash
   telegram-notify "hello from telegram-notify"
   telegram-notify log --limit 5
   ```

## Account resolution

- One argument → message, sent to the default account.
- Two arguments → first is the account name, second is the message.
- The default account comes from `TELEGRAM_NOTIFY_DEFAULT_ACCOUNT`, else
  `default_account` in `config.toml`, else `default`.
- `accounts` shows every account from both sources and marks the default. If
  the user is unsure which account to use, run `accounts` first.

## Env vs config precedence

Environment variables beat the config file, per field. An account can be
defined entirely from env.

| Variable | Effect |
| --- | --- |
| `TELEGRAM_NOTIFY_DEFAULT_ACCOUNT` | Default account name |
| `TELEGRAM_NOTIFY_<ACCOUNT>_TOKEN` | Bot token for `<ACCOUNT>` |
| `TELEGRAM_NOTIFY_<ACCOUNT>_CHAT_ID` | Chat id for `<ACCOUNT>` |
| `TELEGRAM_NOTIFY_HOME` | Override config dir (`~/.telegram-notify`) |
| `TELEGRAM_NOTIFY_DB` | Override sqlite path (`~/.telegram-notify/notifications.db`) |

`<ACCOUNT>` is the account name uppercased with every non-alphanumeric
character replaced by `_`: `work-alerts` → `TELEGRAM_NOTIFY_WORK_ALERTS_TOKEN`.
Env-only accounts are named lowercase after that normalization (`work_alerts`).
Overriding only the chat id is valid — the token still comes from
`config.toml`.

Config file rules: unknown keys are rejected; `chat_id` accepts string or
integer; keep the file at `chmod 600`.

## Examples

Cron, daily at 09:00:

```cron
0 9 * * * telegram-notify "Daily report ready"
```

Cron to a named account:

```cron
*/15 * * * * telegram-notify work "backup check: ok" || telegram-notify retry
```

CI or a script:

```bash
if ! ./deploy.sh; then
  telegram-notify work "deploy failed on $(hostname)" || exit 1
fi
```

Using env only (no config file):

```bash
export TELEGRAM_NOTIFY_DEFAULT_ACCOUNT=work
export TELEGRAM_NOTIFY_WORK_TOKEN="123456:ABC-DEF..."
export TELEGRAM_NOTIFY_WORK_CHAT_ID="-1001234567890"
telegram-notify "deploy is live"
```

## Verify delivery and retry

```bash
telegram-notify log --limit 10                 # newest first
telegram-notify log --status failed             # only failures
telegram-notify log --status pending            # unresolved rows
telegram-notify log --json                      # machine-readable
telegram-notify retry 42                        # re-send row 42
telegram-notify retry                           # re-send all failed + pending
```

Status meanings:

| Status | Meaning |
| --- | --- |
| `sent` | Delivered; row carries the Telegram `telegram_message_id` |
| `failed` | The attempt returned an error. Only an explicit `retry` re-sends |
| `pending` | Inserted but never resolved (crash leftover). Flushed automatically before the next send |

`retry` exits `1` if any retried row still fails. After a retry, check `log`
again before telling the user it was delivered.

## Pitfalls

- **4096 characters max.** Telegram rejects longer messages. `telegram-notify`
  does not split; truncate or summarize before sending.
- **Rate limits.** About 1 message/second per chat and ~30 messages/second per
  bot. On `429` the CLI surfaces Telegram's `retry_after` hint — wait that long
  before trying again, or the retry will fail again.
- **Timeouts can duplicate.** Each send has a 10s HTTP timeout. A timed-out
  request is recorded `failed`; retrying it could deliver a duplicate in that
  rare case.
- **Secrets.** Never print tokens; `accounts` already redacts them. Never
  commit `config.toml`; use `chmod 600`. If a token leaked (shell history, CI
  log), have the user `/revoke` it in @BotFather and issue a new one.
- **No scheduling.** Do not try to make `telegram-notify` repeat or wait. Use
  cron, launchd, systemd, or the job runner at hand.
- **Do not invent flags.** Only the commands and flags listed above exist. If a
  task seems to need something else, tell the user instead of passing an
  unknown flag.
