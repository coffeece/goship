package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/coffeece/goship/internal/deploy"
	"github.com/coffeece/goship/internal/portal"
	"github.com/coffeece/goship/internal/render"
	"github.com/spf13/cobra"
)

// resizeRow is a sizeRow with a marker for the size the cluster runs on.
type resizeRow struct {
	Slug     string `table:"SLUG"`
	VCPU     int    `table:"VCPU"`
	Memory   string `table:"MEMORY"`
	Disk     string `table:"DISK"`
	Provider string `table:"PROVIDER"`
	GoShip   string `table:"GOSHIP"`
	Current  string `table:"CURRENT"`
}

// newClustersCmd is the plural lister, matching `apps`.
func newClustersCmd(app *App) *cobra.Command {
	list := func(client *portal.Client, ctx context.Context, org string) ([]portal.Cluster, error) {
		clusters, err := client.Clusters(ctx, org)
		// The JSON keeps the wire type; a table names what a managed cluster is.
		if err != nil || app.Global.Output == render.JSON {
			return clusters, err
		}
		for i := range clusters {
			clusters[i].Type = deploy.ClusterTypeLabel(&clusters[i])
		}
		return clusters, nil
	}
	return newOrgListCmd(app, "clusters", "List the clusters the current organization can use, or --all of them", list, skipForbiddenPlaces)
}

func newClusterCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cluster",
		Short: "Manage the clusters your environments run on (your own machines or Kubernetes)",
	}

	var details bool
	info := &cobra.Command{
		Use:     "info <cluster>",
		Aliases: []string{"show"},
		Short:   "Show a cluster, and why it failed or the command its server waits for",
		Args:    cobra.ExactArgs(1),
		RunE: orgRunE(app, func(cmd *cobra.Command, org string, args []string) error {
			id, err := deploy.ResolveCluster(cmd.Context(), app.Portal(), org, args[0])
			if err != nil {
				return err
			}
			c, err := app.Portal().Cluster(cmd.Context(), org, id)
			if err != nil {
				return err
			}
			if app.Global.Output == render.JSON {
				return app.Renderer().Render(c)
			}
			row := *c
			row.Host = printable(row.Host)
			row.Type = printable(deploy.ClusterTypeLabel(c))
			if err := app.Renderer().Render(&row); err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if c.Server != nil {
				fmt.Fprintln(out, serverLine(c))
			}
			if deploy.IsManaged(c) {
				printManaged(out, c)
			}
			if stage := printable(c.Stage); stage != "" && c.Status != "active" && c.Status != "error" && c.Status != "resizing" {
				fmt.Fprintf(out, "Stage: %s\n", stageTitle(stage))
			}
			if c.Status == "resizing" && c.Stage != "" {
				fmt.Fprintf(out, "Resize stage: %s\n", c.Stage)
			}
			if c.ResizeMessage != "" {
				fmt.Fprintln(out, c.ResizeMessage)
			}
			failed := c.Status == "error" || clusterWaiting(c)
			switch {
			case c.Status == "error":
				printFailureReason(out, c)
				if c.CanRetry {
					fmt.Fprintf(out, "Try again: goship cluster retry %s\n", c.Name)
				}
				if deploy.IsManaged(c) && c.FailureCode == "removal_failed" {
					fmt.Fprintf(out, "Remove again: goship cluster rm %s\n", c.Name)
				}
				// A command on show is not offered again: a new one would
				// replace it.
				if c.CanNewCommand && c.Install == nil {
					fmt.Fprintf(out, "New command: goship cluster command %s\n", c.Name)
				}
			case clusterWaiting(c):
				// The server ran the command and failed its checks; the
				// cluster still waits, for the command once fixed.
				checksFailed := c.FailureCode != ""
				if checksFailed {
					printFailureReason(out, c)
				}
				switch {
				case c.Install != nil && checksFailed:
					fmt.Fprintln(out, "Fix what is listed and run the command again.")
				case c.Install != nil:
				case c.CanNewCommand && checksFailed:
					fmt.Fprintf(out, "Fix what is listed, then get a new command and run it: goship cluster command %s\n", c.Name)
				case c.CanNewCommand:
					fmt.Fprintf(out, "The command expired. Get a new one: goship cluster command %s\n", c.Name)
				}
			}
			// The sentence names the first failed check; every one is in the details.
			if failed && !details && c.FailureDetails != "" {
				fmt.Fprintf(out, "Details: goship cluster info %s --details\n", c.Name)
			}
			printInstall(out, c)
			if failed && details && c.FailureDetails != "" {
				fmt.Fprintln(out, printableText(c.FailureDetails))
			}
			return nil
		}),
	}
	info.Flags().BoolVar(&details, "details", false, "also print what the server printed when it failed")

	sizes := &cobra.Command{
		Use:   "sizes <cluster>",
		Short: "List the sizes a cluster's machine can be resized to, with prices",
		Args:  cobra.ExactArgs(1),
		RunE: orgRunE(app, func(cmd *cobra.Command, org string, args []string) error {
			id, err := deploy.ResolveCluster(cmd.Context(), app.Portal(), org, args[0])
			if err != nil {
				return err
			}
			options, err := app.Portal().ClusterSizes(cmd.Context(), org, id)
			if err != nil {
				return err
			}
			if app.Global.Output == render.JSON {
				return app.Renderer().Render(options)
			}
			rows := make([]resizeRow, len(options))
			for i, o := range options {
				r := newSizeRow(o.CloudSize)
				rows[i] = resizeRow{Slug: r.Slug, VCPU: r.VCPU, Memory: r.Memory, Disk: r.Disk, Provider: r.Provider, GoShip: r.GoShip}
				if o.Current {
					rows[i].Current = "current"
				}
			}
			return app.Renderer().Render(rows)
		}),
	}

	var size string
	resize := &cobra.Command{
		Use:   "resize <cluster> --size <slug>",
		Short: "Change a cluster's machine size (see `goship cluster sizes`)",
		Args:  cobra.ExactArgs(1),
	}
	resize.Flags().StringVar(&size, "size", "", "machine size slug (required, see `goship cluster sizes`)")
	_ = resize.MarkFlagRequired("size")
	resize.RunE = orgRunE(app, func(cmd *cobra.Command, org string, args []string) error {
		id, err := deploy.ResolveCluster(cmd.Context(), app.Portal(), org, args[0])
		if err != nil {
			return err
		}
		if err := confirm(cmd, app.Global.Yes, "Resize cluster %q of %s to %s? Every app on it is down for a few minutes.", args[0], org, size); err != nil {
			return err
		}
		if _, err := app.Portal().ResizeCluster(cmd.Context(), org, id, size); err != nil {
			return deploy.ResizeReconnectHint(app.Portal().DashboardURL(), org, id, err)
		}
		return app.Renderer().Message("Cluster %s is resizing to %s. Follow it with `goship cluster info %s`.", args[0], size, args[0])
	})

	remove := &cobra.Command{
		Use:     "rm <cluster>",
		Aliases: []string{"remove", "delete"},
		Short:   "Disconnect a cluster",
		Args:    cobra.ExactArgs(1),
	}
	var destroy bool
	remove.Flags().BoolVar(&destroy, "destroy-server", false, "also destroy the machine at the cloud provider")
	remove.RunE = orgRunE(app, func(cmd *cobra.Command, org string, args []string) error {
		c, err := deploy.FindCluster(cmd.Context(), app.Portal(), org, args[0])
		if err != nil {
			return err
		}
		id := c.ID
		if deploy.IsManaged(c) {
			return removeManaged(cmd, app, org, args[0], c, destroy)
		}
		question := "Disconnect cluster %q of %s?"
		if destroy {
			question = "Disconnect cluster %q of %s and destroy its machine at the cloud provider?"
		}
		if err := confirm(cmd, app.Global.Yes, question, args[0], org); err != nil {
			return err
		}
		if err := app.Portal().DeleteCluster(cmd.Context(), org, id, destroy); err != nil {
			return err
		}
		// Destroying the machine runs on after the API answers, so this says
		// it is underway, not done.
		if destroy {
			return app.Renderer().Message("Cluster %s is being removed; its machine will be destroyed — `goship clusters` shows when it is gone.", args[0])
		}
		return app.Renderer().Message("Cluster %s disconnected.", args[0])
	})

	cmd.AddCommand(newClusterCreateCmd(app), info, newClusterRetryCmd(app), newClusterCommandCmd(app), sizes, resize, newClusterScaleCmd(app), remove)
	return cmd
}

// printManaged is what a managed cluster's info adds: where it runs, its
// nodes, its version, its name at the provider and what is wrong with it.
func printManaged(w io.Writer, c *portal.Cluster) {
	lines := []struct{ label, value string }{
		{"Provider", deploy.ProviderName(deploy.ClusterProvider(c))},
		{"Region", c.CloudRegion},
		{"Machine type", c.CloudSize},
		{"Nodes", deploy.ClusterNodes(c)},
		{"Kubernetes", c.KubernetesVersion},
		{"Name at the provider", c.CloudClusterID},
		{"Health", deploy.ClusterHealth(c)},
	}
	for _, l := range lines {
		if v := printable(l.value); v != "" {
			fmt.Fprintf(w, "%s: %s\n", l.label, v)
		}
	}
}

// removeManaged removes a Kubernetes cluster the provider runs, which deletes
// it in the customer's account: the API refuses it without destroy_server,
// so a removal that is not asked about needs --destroy-server.
func removeManaged(cmd *cobra.Command, app *App, org, ref string, c *portal.Cluster, destroy bool) error {
	provider := deploy.ProviderName(deploy.ClusterProvider(c))
	if app.Global.Yes && !destroy {
		return fmt.Errorf("removing cluster %s deletes it in your %s account, with its load balancer and disks; add --destroy-server to remove it without being asked", ref, provider)
	}
	if err := confirm(cmd, app.Global.Yes, "Remove cluster %q of %s? This deletes it in your %s account, with its load balancer and disks.", ref, org, provider); err != nil {
		return err
	}
	if err := app.Portal().DeleteCluster(cmd.Context(), org, c.ID, true); err != nil {
		return err
	}
	return app.Renderer().Message("Cluster %s is being deleted in your %s account; this can take up to half an hour. `goship clusters` shows when it is gone.", ref, provider)
}

// serverLine is what the server reported about itself, on one line, cleaned
// of anything that would drive the terminal.
func serverLine(c *portal.Cluster) string {
	s := c.Server
	host := printable(c.Host)
	line := "Server: "
	switch {
	case host != "" && c.Port != 0:
		line += fmt.Sprintf("%s:%d, ", host, c.Port)
	case host != "":
		line += host + ", "
	}
	return line + fmt.Sprintf("%d vCPU, %.1f GB of memory, %d GB of disk, %s", s.VCPU, float64(s.MemoryMiB)/1024, s.DiskGiB, printable(s.System))
}

// ExitCode ends the process with that status. The command already said why
// on stderr, so there is nothing more to print.
type ExitCode int

func (c ExitCode) Error() string { return fmt.Sprintf("exit status %d", int(c)) }

// newMovedNodeCmds keep `goship node …` and `goship nodes` from failing as
// unknown commands: hidden, they take any arguments and point at `cluster`.
func newMovedNodeCmds() []*cobra.Command {
	moved := func(use string) *cobra.Command {
		return &cobra.Command{
			Use:                use,
			Short:              "moved: use goship cluster …",
			Hidden:             true,
			DisableFlagParsing: true,
			Args:               cobra.ArbitraryArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				fmt.Fprintln(cmd.ErrOrStderr(), `node commands are now "goship cluster …"`)
				return ExitCode(2)
			},
		}
	}
	return []*cobra.Command{moved("node"), moved("nodes")}
}
