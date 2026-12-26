package cli

import (
	"errors"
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

// kubernetesOptionsAnswer is the options with GoShip's band, for --json.
type kubernetesOptionsAnswer struct {
	*portal.KubernetesOptions
	GoShipBand *deploy.BandQuote `json:"goship_band,omitempty"`
}

func newCloudKubernetesCmd(app *App) *cobra.Command {
	var region, size string
	var nodes, maxNodes int
	cmd := &cobra.Command{
		Use:   "kubernetes <account> [--region <zone> [--size <machine type> --nodes <n> [--max-nodes <m>]]]",
		Short: "List the zones and machine types for a Kubernetes cluster the provider runs in a cloud account",
		Long: "Lists what `goship cluster create --kubernetes` can use on a connected cloud\n" +
			"account: the zones, and with --region <zone> the nodes' machine types with\n" +
			"the provider's prices, the Kubernetes version a new cluster runs and the\n" +
			"provider's own costs for the cluster. With --size and --nodes (and\n" +
			"--max-nodes) it also says what GoShip charges a month: the band of the\n" +
			"nodes' total vCPUs, and the band the cluster can reach. GoShip bills the\n" +
			"highest band a cluster reaches in a billing period, even after it shrinks.\n" +
			"When the account's connection does not allow Kubernetes clusters yet, it\n" +
			"says how to update it (on Google Cloud: goship cloud connect gcp --kubernetes).\n" +
			"When the project holds clusters GoShip did not create, it names them first:\n" +
			"GoShip's role can administer those too.",
		Args: cobra.ExactArgs(1),
	}
	cmd.Flags().StringVar(&region, "region", "", "a zone on Google Cloud, such as southamerica-east1-a: list its machine types")
	cmd.Flags().StringVar(&size, "size", "", "with --region and --nodes: the nodes' machine type, to price GoShip's band")
	cmd.Flags().IntVar(&nodes, "nodes", 0, "with --region and --size: how many nodes, to price GoShip's band")
	cmd.Flags().IntVar(&maxNodes, "max-nodes", 0, "with --region, --size and --nodes: the band the cluster can reach adding nodes up to this many")

	cmd.RunE = cloudRunE(app, func(cmd *cobra.Command, org string, args []string) error {
		if nodes < 0 {
			return errors.New("--nodes must be at least 1")
		}
		if maxNodes < 0 {
			return errors.New("--max-nodes cannot be negative")
		}
		priced := size != "" || nodes != 0 || maxNodes != 0
		if priced && (region == "" || size == "" || nodes < 1) {
			return errors.New("GoShip's price needs --region, --size and --nodes")
		}
		account, err := deploy.ResolveCloudAccount(cmd.Context(), app.Portal(), org, args[0])
		if err != nil {
			return err
		}
		opts, err := kubernetesOptions(cmd, app, org, account, region)
		if err != nil {
			return err
		}
		var quote *deploy.BandQuote
		if priced {
			q := deploy.QuoteKubernetesBand(cmd.Context(), app.Portal(), opts, size, nodes, maxNodes)
			quote = &q
		}
		if app.Global.Output == render.JSON {
			return app.Renderer().Render(kubernetesOptionsAnswer{KubernetesOptions: opts, GoShipBand: quote})
		}
		if notice := deploy.OtherClustersNotice(opts); notice != "" {
			fmt.Fprintln(cmd.OutOrStdout(), printable(notice))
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
		if quote != nil {
			fmt.Fprintln(out, printable(quote.Summary))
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
