package cmd

import (
	"encoding/json"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/Martins6/telegram-notify/internal/config"
	"github.com/Martins6/telegram-notify/internal/store"
	"github.com/spf13/cobra"
)

// logRow is the JSON shape printed by `telegram-notify log --json`.
type logRow struct {
	ID                int64  `json:"id"`
	Account           string `json:"account"`
	ChatID            string `json:"chat_id"`
	Message           string `json:"message"`
	Status            string `json:"status"`
	Attempts          int    `json:"attempts"`
	TelegramMessageID int64  `json:"telegram_message_id,omitempty"`
	Error             string `json:"error,omitempty"`
	CreatedAt         string `json:"created_at"`
	UpdatedAt         string `json:"updated_at"`
	SentAt            string `json:"sent_at,omitempty"`
}

func newLogCmd() *cobra.Command {
	var (
		limit  int
		status string
		asJSON bool
	)

	cmd := &cobra.Command{
		Use:   "log",
		Short: "Show the notification log",
		Long:  "Show stored notifications, newest first.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			switch status {
			case "", store.StatusPending, store.StatusSent, store.StatusFailed:
			default:
				return fmt.Errorf("invalid --status %q (want pending, sent or failed)", status)
			}

			cfg, err := config.LoadDefault()
			if err != nil {
				return err
			}
			st, err := store.Open(cfg.DBPath())
			if err != nil {
				return fmt.Errorf("open database: %w", err)
			}
			defer st.Close()

			rows, err := st.List(status, limit)
			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()
			if asJSON {
				entries := make([]logRow, 0, len(rows))
				for _, r := range rows {
					entries = append(entries, logRow{
						ID:                r.ID,
						Account:           r.Account,
						ChatID:            r.ChatID,
						Message:           r.Message,
						Status:            r.Status,
						Attempts:          r.Attempts,
						TelegramMessageID: r.TelegramMessageID,
						Error:             r.Error,
						CreatedAt:         r.CreatedAt,
						UpdatedAt:         r.UpdatedAt,
						SentAt:            r.SentAt,
					})
				}
				data, err := json.MarshalIndent(entries, "", "  ")
				if err != nil {
					return err
				}
				fmt.Fprintln(out, string(data))
				return nil
			}

			if len(rows) == 0 {
				fmt.Fprintln(out, "no notifications")
				return nil
			}

			w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "ID\tCREATED\tACCOUNT\tSTATUS\tATTEMPTS\tTG_ID\tMESSAGE\tERROR")
			for _, r := range rows {
				tgID := "-"
				if r.TelegramMessageID != 0 {
					tgID = fmt.Sprintf("%d", r.TelegramMessageID)
				}
				fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%d\t%s\t%s\t%s\n",
					r.ID, r.CreatedAt, r.Account, r.Status, r.Attempts, tgID,
					truncate(r.Message, 60), orDash(truncate(r.Error, 60)))
			}
			return w.Flush()
		},
	}

	cmd.Flags().IntVar(&limit, "limit", 20, "maximum number of rows to show")
	cmd.Flags().StringVar(&status, "status", "", "filter by status: pending, sent or failed")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print rows as a JSON array")
	return cmd
}

// truncate flattens whitespace and cuts s to at most max runes.
func truncate(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max <= 3 {
		return string(r[:max])
	}
	return string(r[:max-3]) + "..."
}
