// OpenCode V2 server plugin for telegram-notify.
//
// It registers two tools that shell out to the `telegram-notify` CLI:
//
//   telegram_notify           send a message (optionally to a named account)
//   telegram_notify_accounts  list configured accounts
//
// Install from GitHub:
//
//   opencode plugin add github:Martins6/telegram-notify
//
// Plugin options (in opencode.json(c)):
//
//   { "plugins": [{ "package": "github:Martins6/telegram-notify", "options": { "binary": "/opt/homebrew/bin/telegram-notify" } }] }
//
// `binary` defaults to "telegram-notify" resolved from PATH.

import { execFile } from "node:child_process"
import { promisify } from "node:util"
import { Plugin } from "@opencode/plugin"

const execFileAsync = promisify(execFile)

const MAX_OUTPUT = 2000
const TIMEOUT_MS = 20_000

type RunResult = { stdout: string; stderr: string }
type RunError = { stdout?: string; stderr?: string; message?: string }

function clip(text: string, fallback: string): string {
  const trimmed = (text ?? "").trim()
  if (!trimmed) return fallback
  return trimmed.length > MAX_OUTPUT ? `${trimmed.slice(0, MAX_OUTPUT)}...` : trimmed
}

function run(binary: string, args: string[], signal?: AbortSignal): Promise<RunResult> {
  return execFileAsync(binary, args, { timeout: TIMEOUT_MS, signal, maxBuffer: 1024 * 1024 }) as Promise<RunResult>
}

function failure(binary: string, error: unknown): string {
  const e = error as RunError
  const detail = clip(e.stderr ?? "", clip(e.stdout ?? "", clip(e.message ?? String(error), "unknown error")))
  return `telegram-notify failed: ${detail}`
}

export default Plugin.define({
  id: "telegram-notify",
  async setup(ctx) {
    const configured = (ctx.options as { binary?: unknown } | undefined)?.binary
    const binary = typeof configured === "string" && configured.trim() !== "" ? configured.trim() : "telegram-notify"

    await ctx.tool.transform((editor) => {
      editor.add({
        name: "telegram_notify",
        description:
          "Send a Telegram notification to the user through the telegram-notify CLI. Use it for alerts, " +
          "completion notices, or anything the user should receive on Telegram. Pass account to choose a " +
          "configured account; omit it to use the default account. Every send is logged and can be retried.",
        input: {
          type: "object",
          properties: {
            message: { type: "string", description: "Message text (Telegram limit: 4096 characters)" },
            account: { type: "string", description: "Account name; omit for the default account" },
          },
          required: ["message"],
          additionalProperties: false,
        },
        options: { codemode: true },
        execute: async (input, context) => {
          const { message, account } = input as { message: string; account?: string }
          const args = account && account.trim() !== "" ? [account.trim(), message] : [message]
          try {
            const { stdout, stderr } = await run(binary, args, (context as { signal?: AbortSignal } | undefined)?.signal)
            return { content: clip(stdout, clip(stderr, "sent")) }
          } catch (error) {
            return { content: failure(binary, error) }
          }
        },
      })

      editor.add({
        name: "telegram_notify_accounts",
        description:
          "List the Telegram accounts configured for telegram-notify: account name, chat id, whether it comes " +
          "from config.toml or the environment, and which account is the default.",
        input: {
          type: "object",
          properties: {},
          additionalProperties: false,
        },
        options: { codemode: true },
        execute: async (_input, context) => {
          try {
            const { stdout, stderr } = await run(binary, ["accounts"], (context as { signal?: AbortSignal } | undefined)?.signal)
            return { content: clip(stdout, clip(stderr, "no accounts configured")) }
          } catch (error) {
            return { content: failure(binary, error) }
          }
        },
      })
    })
  },
})
