package cmd

import (
	"fmt"
	"os"

	"github.com/Martins6/telegram-notify/internal/config"
	"github.com/spf13/cobra"
)

func newConfigCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Configuration helpers",
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "path",
		Short: "Print config and database paths",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.LoadDefault()
			if err != nil {
				return err
			}
			state := "missing"
			if _, err := os.Stat(cfg.Path); err == nil {
				state = "found"
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "config dir:      %s\n", cfg.Dir)
			fmt.Fprintf(out, "config file:     %s (%s)\n", cfg.Path, state)
			fmt.Fprintf(out, "database:        %s\n", cfg.DBPath())
			fmt.Fprintf(out, "default account: %s\n", cfg.DefaultAccount)
			return nil
		},
	})
	return cmd
}
