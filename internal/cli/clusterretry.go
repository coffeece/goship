package cli

import (
	"time"

	"github.com/coffeece/goship/internal/deploy"
	"github.com/coffeece/goship/internal/render"
	"github.com/spf13/cobra"
)

func newClusterRetryCmd(app *App) *cobra.Command {
	var noWait bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "retry <cluster>",
		Short: "Try a failed installation again, from the stage that failed",
		Args:  cobra.ExactArgs(1),
		RunE: orgRunE(app, func(cmd *cobra.Command, org string, args []string) error {
			id, err := deploy.ResolveCluster(cmd.Context(), app.Portal(), org, args[0])
			if err != nil {
				return err
			}
			c, err := app.Portal().RetryCluster(cmd.Context(), org, id)
			if err != nil {
				return err
			}
			if app.Global.Output == render.JSON {
				return app.Renderer().Render(c)
			}
			if noWait {
				return app.Renderer().Message("Cluster %s is installing again; not waiting (--no-wait). `goship cluster info %s` shows where it got to.", c.Name, c.Name)
			}
			ctx, stop := interruptible(cmd.Context())
			defer stop()
			return followCluster(ctx, app.Portal(), followOpts{
				out: cmd.OutOrStdout(), errw: cmd.ErrOrStderr(), verbose: app.Global.Verbose,
				org: org, id: c.ID, name: c.Name, timeout: timeout,
				waiting: clusterWaiting(c),
			})
		}),
	}
	cmd.Flags().BoolVar(&noWait, "no-wait", false, "return once the retry is accepted, without following the installation")
	cmd.Flags().DurationVar(&timeout, "timeout", 30*time.Minute, "how long to follow the installation before giving up; 0 follows until it ends (the installation goes on either way)")
	return cmd
}
