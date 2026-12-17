package cli

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/coffeece/goship/internal/deploy"
	"github.com/coffeece/goship/internal/portal"
	"github.com/coffeece/goship/internal/render"
	"github.com/spf13/cobra"
)

func newClusterCommandCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "command <cluster>",
		Short: "Get a new command to run on a cluster's server; the previous one stops working",
		Args:  cobra.ExactArgs(1),
		RunE: orgRunE(app, func(cmd *cobra.Command, org string, args []string) error {
			id, err := deploy.ResolveCluster(cmd.Context(), app.Portal(), org, args[0])
			if err != nil {
				return err
			}
			c, err := app.Portal().NewClusterCommand(cmd.Context(), org, id)
			if err != nil {
				return err
			}
			if app.Global.Output == render.JSON {
				return app.Renderer().Render(c)
			}
			printInstall(cmd.OutOrStdout(), c)
			return nil
		}),
	}
}

// printInstall shows the command to run on the server, until when it works
// and what the server's firewall must let in.
func printInstall(w io.Writer, c *portal.Cluster) {
	in := c.Install
	if in == nil {
		return
	}
	command := printable(in.Command)
	fmt.Fprintf(w, "Run this on your server:\n\n  %s\n\n", command)

	expires := in.ExpiresAt.UTC()
	today := clock().UTC()
	var when string
	switch expires.Format(time.DateOnly) {
	case today.Format(time.DateOnly):
		when = expires.Format("15:04 UTC")
	case today.AddDate(0, 0, 1).Format(time.DateOnly):
		when = expires.Format("15:04 UTC") + " tomorrow"
	default:
		when = expires.Format("2006-01-02 15:04 UTC")
	}
	fmt.Fprintf(w, "Valid until %s, for one server.\n", when)

	if groups := firewallGroups(in.Ports); len(groups) > 0 {
		fmt.Fprintf(w, "Open at your provider's firewall: %s.\n", strings.Join(groups, "; "))
	}
	// Through a pipe, sh takes the script's own arguments after -s --. Any
	// other wording of the command would turn the line into a broken one.
	if piped := strings.TrimRight(command, " "); strings.HasSuffix(piped, "| sudo sh") {
		fmt.Fprintf(w, "If your server's public address is not the one it reaches the internet from: %s -s -- --ip <address>\n", piped)
	}
}

// firewallGroups are the ports grouped by where they must be open from, in
// the order the API listed them: "22 and 6443 to 198.51.100.7".
func firewallGroups(ports []portal.InstallPort) []string {
	var froms []string
	byFrom := map[string][]string{}
	for _, p := range ports {
		from := printable(p.From)
		if !slices.Contains(froms, from) {
			froms = append(froms, from)
		}
		byFrom[from] = append(byFrom[from], strconv.Itoa(p.Port))
	}
	groups := make([]string, len(froms))
	for i, from := range froms {
		who := from
		if from == "anywhere" {
			who = "everyone"
		}
		groups[i] = andList(byFrom[from]) + " to " + who
	}
	return groups
}

// andList is "a", "a and b", "a, b and c".
func andList(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}
