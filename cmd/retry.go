package cmd

import (
	"context"
	"fmt"
	"strconv"

	"github.com/Martins6/telegram-notify/internal/config"
	"github.com/Martins6/telegram-notify/internal/store"
	"github.com/spf13/cobra"
)

func newRetryCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "retry [id]",
		Short: "Re-send failed and pending notifications",
		Long: "Re-send notifications recorded as failed or pending.\n\n" +
			"Without an id every failed and pending notification is retried.\n" +
			"With an id only that notification is retried; an already-sent row is refused.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var id int64
			if len(args) == 1 {
				v, err := strconv.ParseInt(args[0], 10, 64)
				if err != nil || v <= 0 {
					return fmt.Errorf("invalid notification id %q", args[0])
				}
				id = v
			}

			cfg, err := config.LoadDefault()
			if err != nil {
				return err
			}
			svc, closeStore, err := newService(cfg)
			if err != nil {
				return err
			}
			defer closeStore()

			res, retryErr := svc.Retry(context.Background(), id)
			out := cmd.OutOrStdout()
			if res != nil {
				if len(res.Rows) == 0 {
					fmt.Fprintln(out, "nothing to retry")
				}
				for _, row := range res.Rows {
					if row.Status == store.StatusSent {
						fmt.Fprintf(out, "retried id=%d account=%s status=sent message_id=%d attempts=%d\n",
							row.ID, row.Account, row.TelegramMessageID, row.Attempts)
						continue
					}
					fmt.Fprintf(out, "retried id=%d account=%s status=%s attempts=%d error=%q\n",
						row.ID, row.Account, row.Status, row.Attempts, row.Error)
				}
			}
			return retryErr
		},
	}
}
