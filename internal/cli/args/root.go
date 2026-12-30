// Package args holds terminal-channel plumbing (root command, exit codes,
// and manifest scaffolding).
package args

import (
	"context"

	"github.com/spf13/cobra"
	"go.uber.org/fx"
)

// NewRootCmd returns the root forge command.
func NewRootCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "forge",
		Short: "Declarative TOML-driven build orchestrator",
	}
}

// RegisterRootCmd executes the root command via the fx lifecycle.
func RegisterRootCmd(rootCmd *cobra.Command, lc fx.Lifecycle) {
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			rootCmd.SetContext(ctx)
			return rootCmd.Execute()
		},
	})
}
