package cli

import (
	"fmt"

	"github.com/coffeece/goship/internal/deploy"
	"github.com/coffeece/goship/internal/portal"
	"github.com/coffeece/goship/internal/render"
	"github.com/spf13/cobra"
)

// kubernetesSizeRow is the table view of a node's machine type.
type kubernetesSizeRow struct {
	Slug     string `table:"SLUG"`
	VCPU     int    `table:"VCPU"`
	Memory   string `table:"MEMORY"`
	Provider string `table:"PROVIDER"`
}

func newCloudKubernetesCmd(app *App) *cobra.Command {
	var region string
	cmd := &cobra.Command{
		Use:   "kubernetes <account> [--region <zone>]",
		Short: "List the zones and machine types for a Kubernetes cluster the provider runs in a cloud account",
		Long: "Lists what `goship cluster create --kubernetes` can use on a connected cloud\n" +
			"account: the zones, and with --region <zone> the nodes' machine types with\n" +
			"the provider's prices, the Kubernetes version a new cluster runs and the\n" +
			"provider's own costs for the cluster. When the account's connection does not\n" +
			"allow Kubernetes clusters yet, it says how to update it.",
		Args: cobra.ExactArgs(1),
	}
	cmd.Flags().StringVar(&region, "region", "", "a zone on Google Cloud, such as southamerica-east1-a: list its machine types")

	cmd.RunE = cloudRunE(app, func(cmd *cobra.Command, org string, args []string) error {
		account, err := deploy.ResolveCloudAccount(cmd.Context(), app.Portal(), org, args[0])
		if err != nil {
			return err
		}
		opts, err := kubernetesOptions(cmd, app, org, account, region)
		if err != nil {
			return err
		}
		if app.Global.Output == render.JSON {
			return app.Renderer().Render(opts)
		}
		if region == "" {
			zones := make([]portal.CloudRegion, len(opts.Regions))
			for i, z := range opts.Regions {
				zones[i] = portal.CloudRegion{Slug: printable(z.Slug), Label: printable(z.Label), Country: printable(z.Country)}
			}
			return app.Renderer().Render(zones)
		}
		rows := make([]kubernetesSizeRow, len(opts.Sizes))
		for i, s := range opts.Sizes {
			price := "-"
			if s.PriceMonthly != nil {
				price = fmt.Sprintf("%s %s/mo", printable(currencySymbol(s.Currency)), formatAmount(*s.PriceMonthly))
			}
			rows[i] = kubernetesSizeRow{Slug: printable(s.Slug), VCPU: s.VCPU, Memory: fmt.Sprintf("%d GB", s.MemoryMB/1024), Provider: price}
		}
		if err := app.Renderer().Render(rows); err != nil {
			return err
		}
		out := cmd.OutOrStdout()
		if v := printable(opts.Version); v != "" {
			fmt.Fprintf(out, "Kubernetes: %s\n", v)
		}
		for _, c := range opts.Costs {
			fmt.Fprintf(out, "Provider cost: %s\n", costLine(c))
		}
		return nil
	})
	return cmd
}

// costLine is one of the provider's own costs for the cluster: its label,
// the monthly figure when the answer has one, its note and where it is priced.
func costLine(c portal.KubernetesCost) string {
	line := deploy.OneLine(c.Label)
	if c.Monthly != nil {
		line += fmt.Sprintf(", %s %s/mo", deploy.OneLine(currencySymbol(c.Currency)), formatAmount(*c.Monthly))
	}
	if note := deploy.OneLine(c.Note); note != "" {
		line += " (" + note + ")"
	}
	if url := deploy.OneLine(c.URL); url != "" {
		line += ": " + url
	}
	return line
}
