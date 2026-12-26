package cmd

import (
	"fmt"
	"text/tabwriter"

	"github.com/Martins6/telegram-notify/internal/config"
	"github.com/spf13/cobra"
)

func newAccountsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "accounts",
		Short: "List configured accounts",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.LoadDefault()
			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()
			accounts := cfg.List()
			if len(accounts) == 0 {
				fmt.Fprintf(out, "no accounts configured (looked in %s and the environment)\n", cfg.Path)
				return nil
			}

			w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "NAME\tCHAT_ID\tSOURCE\tTOKEN\tDEFAULT")
			for _, a := range accounts {
				mark := ""
				if a.Name == cfg.DefaultAccount {
					mark = "*"
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n",
					a.Name, orDash(a.ChatID), a.Source, orDash(config.RedactToken(a.Token)), mark)
			}
			return w.Flush()
		},
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
