package deploy

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/coffeece/goship/internal/portal"
)

// MatchBand is the band a total of vcpu vCPUs falls in, as the server picks
// it: ascending by ceiling with the no-ceiling band last, ceilings inclusive;
// nil when none fits. The public list holds active, priced bands only, so
// there is nothing to filter: a total the server would bill on a band with no
// price yet is quoted here on the next band up.
func MatchBand(bands []portal.ClusterBand, vcpu int) *portal.ClusterBand {
	sorted := slices.Clone(bands)
	slices.SortStableFunc(sorted, func(a, b portal.ClusterBand) int {
		switch {
		case a.MaxVCPU == b.MaxVCPU:
			return 0
		case a.MaxVCPU == 0:
			return 1
		case b.MaxVCPU == 0:
			return -1
		}
		return a.MaxVCPU - b.MaxVCPU
	})
	for i := range sorted {
		if sorted[i].MaxVCPU == 0 || vcpu <= sorted[i].MaxVCPU {
			return &sorted[i]
		}
	}
	return nil
}

// BandPrice is GoShip's band for a number of nodes and the vCPU total it was
// picked for.
type BandPrice struct {
	Slug       string `json:"slug"`
	Name       string `json:"name"`
	PriceCents int    `json:"price_cents"`
	Currency   string `json:"currency"`
	Price      string `json:"price"`
	VCPU       int    `json:"vcpu"`
	Nodes      int    `json:"nodes"`
}

// BandQuote is what GoShip charges for a Kubernetes cluster: the band of its
// nodes, and with more nodes allowed the band it can reach by itself. Error
// says why the price could not be read; Summary is the one line to show.
type BandQuote struct {
	At      *BandPrice `json:"at,omitempty"`
	UpTo    *BandPrice `json:"up_to,omitempty"`
	Error   string     `json:"error,omitempty"`
	Summary string     `json:"summary"`
}

// QuoteKubernetesBand prices nodes (and up to maxNodes) of the machine type
// size, whose vCPUs come from the options of a zone. A failure is part of the
// quote: the price is said to be unknown, never guessed.
func QuoteKubernetesBand(ctx context.Context, client *portal.Client, opts *portal.KubernetesOptions, size string, nodes, maxNodes int) BandQuote {
	fail := func(reason string) BandQuote {
		msg := "GoShip's price could not be read: " + strings.TrimRight(OneLine(reason), ".") + "."
		return BandQuote{Error: msg, Summary: msg}
	}
	i := slices.IndexFunc(opts.Sizes, func(s portal.KubernetesSize) bool { return s.Slug == size })
	if i < 0 {
		return fail(size + " is not a machine type offered here")
	}
	vcpu := opts.Sizes[i].VCPU
	bands, err := client.ClusterBands(ctx)
	if err != nil {
		return fail(err.Error())
	}
	price := func(n int) (*BandPrice, error) {
		b := MatchBand(bands, n*vcpu)
		if b == nil {
			return nil, fmt.Errorf("no GoShip band covers %d vCPUs", n*vcpu)
		}
		return &BandPrice{Slug: b.Slug, Name: OneLine(b.DisplayName), PriceCents: b.PriceCents, Currency: OneLine(b.Currency),
			Price: FormatBandPrice(b.PriceCents, b.Currency), VCPU: n * vcpu, Nodes: n}, nil
	}
	q := BandQuote{}
	if q.At, err = price(nodes); err != nil {
		return fail(err.Error())
	}
	q.Summary = fmt.Sprintf("GoShip: %s, %s for %d vCPUs (%s)", q.At.Name, q.At.Price, q.At.VCPU, nodesWord(nodes))
	if maxNodes > nodes {
		if q.UpTo, err = price(maxNodes); err != nil {
			return fail(err.Error())
		}
		q.Summary += fmt.Sprintf("; with %s it can reach %s, %s for %d vCPUs", nodesWord(maxNodes), q.UpTo.Name, q.UpTo.Price, q.UpTo.VCPU)
	}
	q.Summary += ". GoShip bills the highest band the cluster reaches in a billing period, even after it shrinks."
	return q
}

func nodesWord(n int) string {
	if n == 1 {
		return "1 node"
	}
	return fmt.Sprintf("%d nodes", n)
}

// FormatBandPrice is a band's monthly price as the CLI shows one: "R$ 99,00/mo".
func FormatBandPrice(cents int, currency string) string {
	// The band route sends the code in lower case ("brl").
	symbol := strings.ToUpper(OneLine(currency))
	if symbol == "BRL" {
		symbol = "R$"
	}
	return fmt.Sprintf("%s %d,%02d/mo", symbol, cents/100, cents%100)
}
