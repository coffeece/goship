package cli

import (
	"errors"
	"time"

	"github.com/coffeece/goship/internal/deploy"
	"github.com/coffeece/goship/internal/portal"
	"github.com/coffeece/goship/internal/render"
	"github.com/spf13/cobra"
)

func newClusterScaleCmd(app *App) *cobra.Command {
	var nodes, maxNodes int
	var size string
	var noWait bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "scale <cluster> [--nodes <n>] [--max-nodes <m>] [--size <slug>]",
		Short: "Change the nodes of a Kubernetes cluster the cloud provider runs: how many, up to how many, of which machine type",
		Long: "Changes a Kubernetes cluster the cloud provider runs (one made with\n" +
			"`goship cluster create --kubernetes`). --nodes is how many nodes it has, the\n" +
			"floor when it scales; --max-nodes lets it add nodes up to that many, and\n" +
			"--max-nodes 0 keeps the count fixed; --size changes the nodes' machine type,\n" +
			"which restarts the apps once. Only what is given changes. A machine's size\n" +
			"changes with `goship cluster resize`.",
		Args: cobra.ExactArgs(1),
	}
	f := cmd.Flags()
	f.IntVar(&nodes, "nodes", 0, "how many nodes; the floor when the cluster scales")
	f.IntVar(&maxNodes, "max-nodes", 0, "let the cluster add nodes up to this many; 0 keeps the count fixed")
	f.StringVar(&size, "size", "", "the nodes' machine type (apps restart once)")
	f.BoolVar(&noWait, "no-wait", false, "return once the change is accepted, without following it")
	f.DurationVar(&timeout, "timeout", time.Hour, "how long to follow the change before giving up; 0 follows until it ends (the change goes on either way)")

	cmd.RunE = orgRunE(app, func(cmd *cobra.Command, org string, args []string) error {
		var req portal.ScaleClusterRequest
		if cmd.Flags().Changed("nodes") {
			req.Nodes = &nodes
		}
		if cmd.Flags().Changed("max-nodes") {
			req.MaxNodes = &maxNodes
		}
		req.Size = size
		if req.Nodes == nil && req.MaxNodes == nil && req.Size == "" {
			return errors.New("pass at least one of --nodes, --max-nodes or --size")
		}
		cl, err := deploy.FindCluster(cmd.Context(), app.Portal(), org, args[0])
		if err != nil {
			return err
		}
		id := cl.ID
		if size != "" {
			if err := confirm(cmd, app.Global.Yes, "Change the machine type of cluster %q of %s to %s? Apps restart once when the machine type changes.", args[0], org, size); err != nil {
				return err
			}
		}
		c, err := app.Portal().ScaleCluster(cmd.Context(), org, id, req)
		if err != nil {
			// The provider is the one the cluster list gave; none given, no hint.
			return deploy.WithProvider(deploy.ClusterProvider(cl), deploy.ScaleReconnectHint(app.Portal().DashboardURL(), org, id, err))
		}
		if app.Global.Output == render.JSON {
			return app.Renderer().Render(c)
		}
		if noWait {
			return app.Renderer().Message("Cluster %s is changing; not waiting (--no-wait). Follow it with `goship cluster info %s`.", c.Name, c.Name)
		}
		ctx, stop := interruptible(cmd.Context())
		defer stop()
		return followCluster(ctx, app.Portal(), followOpts{
			out: cmd.OutOrStdout(), errw: cmd.ErrOrStderr(), verbose: app.Global.Verbose,
			org: org, id: c.ID, name: c.Name, timeout: timeout,
			scale: true, first: c.Stage,
		})
	})
	return cmd
}
