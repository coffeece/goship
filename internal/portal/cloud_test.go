package portal

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

// An older GoShip reads any body on this route as a plain begin, so the ask
// is the exact body the API documents and nothing at all otherwise.
func TestBeginCloudGCPConnectSendsTheAskOnlyWhenAsked(t *testing.T) {
	for _, tc := range []struct {
		kubernetes        bool
		body, contentType string
	}{
		{true, `{"kubernetes":true}`, "application/json"},
		{false, "", ""},
	} {
		var body, contentType string
		c := serve(t, func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			body, contentType = string(b), r.Header.Get("Content-Type")
			w.Write([]byte(`{"ticket":"t","command":"c","shell_url":"u"}`)) //nolint:errcheck
		})
		if _, err := c.BeginCloudGCPConnect(context.Background(), "acme", tc.kubernetes); err != nil {
			t.Fatal(err)
		}
		if body != tc.body || contentType != tc.contentType {
			t.Errorf("kubernetes=%v: body %q, content type %q; want %q, %q", tc.kubernetes, body, contentType, tc.body, tc.contentType)
		}
	}
}

// Absent means Google's list could not be read, which is not the same as a
// project with no other cluster.
func TestKubernetesOptionsKeepsOtherClustersAbsentApartFromEmpty(t *testing.T) {
	for _, tc := range []struct {
		answer    string
		names     []string
		isNil     bool
		total     *int
		roundTrip string
	}{
		{`{"ready":true,"other_clusters":["legacy","prod-old"],"other_clusters_total":23}`, []string{"legacy", "prod-old"}, false, intp(23), `{"ready":true,"other_clusters":["legacy","prod-old"],"other_clusters_total":23}`},
		{`{"ready":true,"other_clusters":[],"other_clusters_total":0}`, []string{}, false, intp(0), `{"ready":true,"other_clusters":[],"other_clusters_total":0}`},
		{`{"ready":true}`, nil, true, nil, `{"ready":true}`},
	} {
		c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Write([]byte(tc.answer)) //nolint:errcheck
		})
		o, err := c.KubernetesOptions(context.Background(), "acme", "acc-1", "")
		if err != nil {
			t.Fatal(err)
		}
		if (o.OtherClusters == nil) != tc.isNil || len(o.OtherClusters) != len(tc.names) {
			t.Errorf("%s: other clusters = %#v", tc.answer, o.OtherClusters)
		}
		for i := range tc.names {
			if o.OtherClusters[i] != tc.names[i] {
				t.Errorf("%s: other clusters = %#v", tc.answer, o.OtherClusters)
			}
		}
		if (o.OtherClustersTotal == nil) != (tc.total == nil) || tc.total != nil && *o.OtherClustersTotal != *tc.total {
			t.Errorf("%s: total = %v", tc.answer, o.OtherClustersTotal)
		}
		if !sameJSON(t, mustJSON(t, o), tc.roundTrip) {
			t.Errorf("%s: re-encoded as %s", tc.answer, mustJSON(t, o))
		}
	}
}

func intp(n int) *int { return &n }

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
