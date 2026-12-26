// Package cmd wires the telegram-notify CLI commands.
package cmd

import (
	"context"
	"fmt"
	"os"

	"github.com/Martins6/telegram-notify/internal/config"
	"github.com/Martins6/telegram-notify/internal/notify"
	"github.com/Martins6/telegram-notify/internal/store"
	"github.com/Martins6/telegram-notify/internal/telegram"
	"github.com/spf13/cobra"
)

const longDescription = `Send one-shot Telegram notifications from the command line.

telegram-notify is a communication module only: it sends a message to a
Telegram chat through the Bot API, records every attempt in sqlite and lets
you retry failures. It does not schedule or repeat anything.

Usage:
  telegram-notify "<message>"              send to the default account
  telegram-notify <account> "<message>"    send to a named account

Configuration is read from ~/.telegram-notify/config.toml and can be
overridden per field with environment variables (TELEGRAM_NOTIFY_<ACCOUNT>_TOKEN,
TELEGRAM_NOTIFY_<ACCOUNT>_CHAT_ID, TELEGRAM_NOTIFY_DEFAULT_ACCOUNT).

Every attempt is stored in ~/.telegram-notify/notifications.db. See
` + "`telegram-notify log`" + ` and ` + "`telegram-notify retry`" + `.`

// NewRootCmd builds the command tree. Tests build it with SetOut/SetErr.
func NewRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "telegram-notify [account] <message>",
		Short:         "Send one-shot Telegram notifications from the command line",
		Long:          longDescription,
		Args:          cobra.RangeArgs(1, 2),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE:          runSend,
	}
	root.AddCommand(
		newAccountsCmd(),
		newLogCmd(),
		newRetryCmd(),
		newConfigCmd(),
		newVersionCmd(),
	)
	return root
}

// Execute runs the CLI and returns the process exit code: 0 on success, 1 on
// any error (failed send, usage error, bad configuration).
func Execute() int {
	if err := NewRootCmd().Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "telegram-notify: %v\n", err)
		return 1
	}
	return 0
}

// parseSendArgs maps positional args to (account, message): one arg is the
// message for the default account, two args are account then message.
func parseSendArgs(args []string) (account, message string) {
	if len(args) == 1 {
		return "", args[0]
	}
	return args[0], args[1]
}

func newService(cfg *config.Config) (*notify.Service, func(), error) {
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		return nil, nil, fmt.Errorf("open database: %w", err)
	}
	svc := &notify.Service{Cfg: cfg, Store: st, Sender: telegram.New()}
	return svc, func() { _ = st.Close() }, nil
}

func runSend(cmd *cobra.Command, args []string) error {
	account, message := parseSendArgs(args)

	cfg, err := config.LoadDefault()
	if err != nil {
		return err
	}
	svc, closeStore, err := newService(cfg)
	if err != nil {
		return err
	}
	defer closeStore()

	res, sendErr := svc.Send(context.Background(), account, message)
	out := cmd.OutOrStdout()
	if res != nil {
		for _, row := range res.Flushed {
			fmt.Fprintln(out, flushedLine(row))
		}
	}
	if sendErr != nil {
		if res != nil && res.Notification.ID != 0 {
			return fmt.Errorf("send failed (recorded as id=%d, re-send with `telegram-notify retry %d`): %w",
				res.Notification.ID, res.Notification.ID, sendErr)
		}
		return sendErr
	}

	n := res.Notification
	fmt.Fprintf(out, "sent id=%d account=%s chat_id=%s message_id=%d\n", n.ID, n.Account, n.ChatID, n.TelegramMessageID)
	return nil
}

func flushedLine(row store.Notification) string {
	if row.Status == store.StatusSent {
		return fmt.Sprintf("flushed id=%d account=%s status=sent message_id=%d", row.ID, row.Account, row.TelegramMessageID)
	}
	return fmt.Sprintf("flushed id=%d account=%s status=%s error=%q", row.ID, row.Account, row.Status, row.Error)
}
