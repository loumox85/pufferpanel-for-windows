package main

import (
	"os"

	"github.com/pufferpanel/pufferpanel/v3/servers/tty"
	"github.com/spf13/cobra"
)

func init() {
	rootCmd.AddCommand(&cobra.Command{
		Use:    tty.ConsoleInterruptCommand + " pid",
		Short:  "Sends Ctrl+C to the console of a process",
		Args:   cobra.ExactArgs(1),
		Hidden: true,
		Run: func(cmd *cobra.Command, args []string) {
			if err := tty.SendConsoleInterrupt(args[0]); err != nil {
				os.Exit(1)
			}
		},
	})
}
