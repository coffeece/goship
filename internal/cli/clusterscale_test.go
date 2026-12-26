package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

const managedClusters = `[{"id":"c1","name":"prod","type":"managed","status":"active","cloud_provider":"gcp","cloud_region":"southamerica-east1-a"},
                          {"id":"n1","name":"vulcan","type":"vps","status":"active","host":"203.0.113.5"}]`

// scaleAPI answers the cluster list, records the scale's raw body and hands
// each read of the cluster to poll.
func scaleAPI(t *testing.T, raw *string, poll http.HandlerFunc) {
	t.Helper()
	origInterval := clusterPollInterval
	clusterPollInterval = time.Millisecond
	t.Cleanup(func() { clusterPollInterval = origInterval })

	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/clusters":
			w.Write([]byte(managedClusters)) //nolint:errcheck
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orgs/acme/clusters/c1/scale":
			var b json.RawMessage
			json.NewDecoder(r.Body).Decode(&b) //nolint:errcheck
			*raw = string(b)
			w.WriteHeader(http.StatusAccepted)
			w.Write([]byte(`{"id":"c1","name":"prod","type":"managed","status":"resizing","stage":"changing_nodes"}`)) //nolint:errcheck
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/clusters/c1" && poll != nil:
			poll(w, r)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})
}

func TestClusterScaleNeedsAFlag(t *testing.T) {
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	_, err := run(t, "", "cluster", "scale", "prod")
	if err == nil || err.Error() != "pass at least one of --nodes, --max-nodes or --size" {
		t.Errorf("err = %v", err)
	}
}

// --max-nodes 0 turns scaling off, so it is sent; what was not given is not.
func TestClusterScaleSendsOnlyTheFlagsGivenAndFollows(t *testing.T) {
	var raw string
	polls := 0
	scaleAPI(t, &raw, func(w http.ResponseWriter, _ *http.Request) {
		polls++
		switch polls {
		case 1:
			w.Write([]byte(`{"id":"c1","name":"prod","type":"managed","status":"resizing","stage":"waiting_cluster"}`)) //nolint:errcheck
		default:
			w.Write([]byte(`{"id":"c1","name":"prod","type":"managed","status":"active"}`)) //nolint:errcheck
		}
	})

	out, err := run(t, "", "cluster", "scale", "prod", "--nodes", "3", "--max-nodes", "0")
	if err != nil {
		t.Fatal(err)
	}
	if raw != `{"nodes":3,"max_nodes":0}` {
		t.Errorf("body = %s", raw)
	}
	for _, s := range []string{"Changing the nodes", "Waiting for the cluster", "Cluster prod is scaled."} {
		if !strings.Contains(out, s) {
			t.Errorf("missing %q:\n%s", s, out)
		}
	}
}

// A failed scale leaves the cluster active; its resize message is the failure.
func TestClusterScaleFailureIsTheResizeMessage(t *testing.T) {
	const msg = "Google Cloud refused the change: quota exceeded. The cluster still has 2 nodes."
	var raw string
	scaleAPI(t, &raw, func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"id":"c1","name":"prod","type":"managed","status":"active","resize_message":"` + msg + `"}`)) //nolint:errcheck
	})

	out, err := run(t, "", "cluster", "scale", "prod", "--nodes", "5")
	if err == nil || err.Error() != msg {
		t.Fatalf("err = %v, want %q", err, msg)
	}
	if strings.Contains(out, "is scaled") {
		t.Errorf("a failed scale reads as done:\n%s", out)
	}
}

// Changing the machine type restarts the apps, so it is asked first.
func TestClusterScaleOfTheSizeAsksFirst(t *testing.T) {
	var raw string
	scaleAPI(t, &raw, nil)

	_, stderr, err := runWithStderr(t, context.Background(), strings.NewReader("n\n"), "cluster", "scale", "prod", "--size", "e2-standard-4")
	if err == nil || err.Error() != "aborted" {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(stderr, `Change the machine type of cluster "prod" of acme to e2-standard-4? Apps restart once when the machine type changes.`) {
		t.Errorf("stderr = %q", stderr)
	}
	if raw != "" {
		t.Errorf("scaled after no: %s", raw)
	}

	out, err := run(t, "", "--yes", "cluster", "scale", "prod", "--size", "e2-standard-4", "--no-wait")
	if err != nil {
		t.Fatal(err)
	}
	if raw != `{"size":"e2-standard-4"}` || !strings.Contains(out, "`goship cluster info prod`") {
		t.Errorf("body = %s, out = %q", raw, out)
	}
}

func TestClusterScaleShowsReconnectMessage(t *testing.T) {
	const msg = "Your Google Cloud account needs to be reconnected in Settings, Cloud accounts."
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Write([]byte(managedClusters)) //nolint:errcheck
			return
		}
		w.WriteHeader(http.StatusConflict)
		w.Write([]byte(`{"error":"` + msg + `","code":"reconnect_required"}`)) //nolint:errcheck
	})
	_, err := run(t, "", "cluster", "scale", "prod", "--nodes", "3")
	if err == nil || !strings.HasPrefix(err.Error(), strings.TrimSuffix(msg, ".")+". Reconnect it from the dashboard: ") ||
		!strings.HasSuffix(err.Error(), "/orgs/acme/clusters/c1/scale") {
		t.Errorf("err = %v", err)
	}
}
