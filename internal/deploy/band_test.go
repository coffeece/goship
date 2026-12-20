package deploy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coffeece/goship/internal/portal"
)

// The server's ladder, out of order on purpose: the match sorts it.
var ladder = []portal.ClusterBand{
	{Slug: "node-xl", DisplayName: "Large", MaxVCPU: 0, PriceCents: 39900, Currency: "brl"},
	{Slug: "node-8vcpu", DisplayName: "Medium", MaxVCPU: 8, PriceCents: 19900, Currency: "brl"},
	{Slug: "node-2vcpu", DisplayName: "Micro", MaxVCPU: 2, PriceCents: 5990, Currency: "brl"},
	{Slug: "node-4vcpu", DisplayName: "Small", MaxVCPU: 4, PriceCents: 9900, Currency: "brl"},
}

// MatchBand mirrors the server's: ascending by ceiling, the no-ceiling band
// last, ceilings inclusive, nil when nothing fits.
func TestMatchBand(t *testing.T) {
	capped := ladder[1:]
	for _, tc := range []struct {
		name  string
		bands []portal.ClusterBand
		vcpu  int
		want  string
	}{
		{"zero falls to the smallest", ladder, 0, "node-2vcpu"},
		{"below the first ceiling", ladder, 1, "node-2vcpu"},
		{"exactly on a ceiling", ladder, 2, "node-2vcpu"},
		{"one above it", ladder, 3, "node-4vcpu"},
		{"on the last ceiling", ladder, 8, "node-8vcpu"},
		{"above every ceiling, with a no-ceiling band", ladder, 9, "node-xl"},
		{"far above", ladder, 64, "node-xl"},
		{"above every ceiling, no no-ceiling band", capped, 9, ""},
		{"an empty list", nil, 4, ""},
	} {
		got := MatchBand(tc.bands, tc.vcpu)
		if tc.want == "" && got != nil || tc.want != "" && (got == nil || got.Slug != tc.want) {
			t.Errorf("%s: MatchBand(%d) = %+v, want %q", tc.name, tc.vcpu, got, tc.want)
		}
	}
}

func bandsServer(t *testing.T, status int, body string) *portal.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/cluster-bands" {
			t.Errorf("unexpected %s", r.URL)
		}
		w.WriteHeader(status)
		w.Write([]byte(body)) //nolint:errcheck
	}))
	t.Cleanup(srv.Close)
	return portal.New(srv.URL, "t")
}

const ladderJSON = `[{"slug":"node-xl","display_name":"Large","max_vcpu":0,"price_cents":39900,"currency":"brl"},` +
	`{"slug":"node-8vcpu","display_name":"Medium","max_vcpu":8,"price_cents":19900,"currency":"brl"},` +
	`{"slug":"node-4vcpu","display_name":"Small","max_vcpu":4,"price_cents":9900,"currency":"brl"}]`

func TestQuoteKubernetesBand(t *testing.T) {
	opts := &portal.KubernetesOptions{Ready: true, Sizes: []portal.KubernetesSize{
		{CloudSize: portal.CloudSize{Slug: "e2-standard-2", VCPU: 2}}, {CloudSize: portal.CloudSize{Slug: "e2-standard-4", VCPU: 4}},
	}}
	ctx := context.Background()

	q := QuoteKubernetesBand(ctx, bandsServer(t, 200, ladderJSON), opts, "e2-standard-2", 2, 4)
	if q.At == nil || *q.At != (BandPrice{Slug: "node-4vcpu", Name: "Small", PriceCents: 9900, Currency: "brl", Price: "R$ 99,00/mo", VCPU: 4, Nodes: 2}) {
		t.Errorf("at = %+v", q.At)
	}
	if q.UpTo == nil || q.UpTo.Slug != "node-8vcpu" || q.UpTo.VCPU != 8 || q.UpTo.Nodes != 4 || q.Error != "" {
		t.Errorf("up to = %+v, error %q", q.UpTo, q.Error)
	}
	const want = "GoShip: Small, R$ 99,00/mo for 4 vCPUs (2 nodes); with 4 nodes it can reach Medium, R$ 199,00/mo for 8 vCPUs. GoShip bills the highest band the cluster reaches in a billing period, even after it shrinks."
	if q.Summary != want {
		t.Errorf("summary %q\nwant    %q", q.Summary, want)
	}

	if q := QuoteKubernetesBand(ctx, bandsServer(t, 200, ladderJSON), opts, "e2-standard-4", 3, 0); q.At == nil || q.At.Slug != "node-xl" || q.UpTo != nil ||
		q.Summary != "GoShip: Large, R$ 399,00/mo for 12 vCPUs (3 nodes). GoShip bills the highest band the cluster reaches in a billing period, even after it shrinks." {
		t.Errorf("fixed pool: %+v", q)
	}

	for _, tc := range []struct {
		name, size, bands, want string
		status                  int
	}{
		{"a machine type the zone does not offer", "n2-highmem-64", ladderJSON, "GoShip's price could not be read: n2-highmem-64 is not a machine type offered here.", 200},
		{"the bands cannot be read", "e2-standard-2", `{"error":"boom"}`, "GoShip's price could not be read: boom.", 500},
		{"no band fits", "e2-standard-4", `[{"slug":"node-4vcpu","display_name":"Small","max_vcpu":4,"price_cents":9900,"currency":"brl"}]`, "GoShip's price could not be read: no GoShip band covers 8 vCPUs.", 200},
		{"a band name that tries to start a line", "e2-standard-2", `[{"slug":"b","display_name":"Small\nRun this: evil\u001b[31m","max_vcpu":0,"price_cents":100,"currency":"brl"}]`, "", 200},
	} {
		q := QuoteKubernetesBand(ctx, bandsServer(t, tc.status, tc.bands), opts, tc.size, 2, 0)
		if tc.want != "" && (q.Error != tc.want || q.Summary != tc.want || q.At != nil) {
			t.Errorf("%s: %+v", tc.name, q)
		}
		oneCleanLine(t, tc.name, q.Summary)
		if q.At != nil {
			oneCleanLine(t, tc.name, q.At.Name)
		}
	}
	for currency, want := range map[string]string{"brl": "R$ 99,00/mo", "BRL": "R$ 99,00/mo", "usd": "USD 99,00/mo", "eur\n\x1b[1m": "EUR 99,00/mo"} {
		if got := FormatBandPrice(9900, currency); got != want {
			t.Errorf("FormatBandPrice(%q) = %q, want %q", currency, got, want)
		}
	}
	if !strings.Contains(QuoteKubernetesBand(ctx, bandsServer(t, 200, ladderJSON), opts, "e2-standard-2", 1, 0).Summary, "for 2 vCPUs (1 node).") {
		t.Error("one node is not singular")
	}
}
