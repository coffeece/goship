package cli

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

const oneCluster = `[{"id":"c1","name":"prod-1","type":"vps","status":"error","host":"203.0.113.10"}]`

func TestRetryFollowsTheCluster(t *testing.T) {
	origInterval := clusterPollInterval
	clusterPollInterval = time.Millisecond
	t.Cleanup(func() { clusterPollInterval = origInterval })

	var retried bool
	polls := 0
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/clusters":
			w.Write([]byte(oneCluster)) //nolint:errcheck
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orgs/acme/clusters/c1/retry":
			retried = true
			w.Write([]byte(`{"id":"c1","name":"prod-1","status":"provisioning","stage":"installing_k3s"}`)) //nolint:errcheck
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/clusters/c1":
			polls++
			if polls == 1 {
				w.Write([]byte(`{"id":"c1","name":"prod-1","status":"provisioning","stage":"installing_k3s"}`)) //nolint:errcheck
				return
			}
			w.Write([]byte(`{"id":"c1","name":"prod-1","status":"active"}`)) //nolint:errcheck
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	out, err := run(t, "", "cluster", "retry", "prod-1")
	if err != nil {
		t.Fatal(err)
	}
	if !retried {
		t.Error("the retry was never asked for")
	}
	for _, want := range []string{"Installing Kubernetes", "Cluster prod-1 is ready."} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
}

func TestRetryNoWaitDoesNotFollow(t *testing.T) {
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/clusters":
			w.Write([]byte(oneCluster)) //nolint:errcheck
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orgs/acme/clusters/c1/retry":
			w.Write([]byte(`{"id":"c1","name":"prod-1","status":"provisioning","stage":"installing_k3s"}`)) //nolint:errcheck
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	out, err := run(t, "", "cluster", "retry", "prod-1", "--no-wait")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "goship cluster info prod-1") {
		t.Errorf("output = %q", out)
	}
}

// A retry the API refuses ends on the API's own sentence.
func TestRetryRefusedPrintsTheAPISentence(t *testing.T) {
	const refusal = "The installation is still running. Wait for it to end."
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/clusters":
			w.Write([]byte(oneCluster)) //nolint:errcheck
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orgs/acme/clusters/c1/retry":
			w.WriteHeader(http.StatusConflict)
			w.Write([]byte(`{"error":"` + refusal + `"}`)) //nolint:errcheck
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	_, err := run(t, "", "cluster", "retry", "prod-1")
	if err == nil || err.Error() != refusal {
		t.Fatalf("got %v", err)
	}
}
