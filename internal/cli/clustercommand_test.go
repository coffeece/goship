package cli

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestCommandPrintsANewCommand(t *testing.T) {
	// The evening before: the command is valid until tomorrow.
	fixClock(t, time.Date(2026, 12, 16, 20, 0, 0, 0, time.UTC))
	var asked bool
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/clusters":
			w.Write([]byte(oneCluster)) //nolint:errcheck
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orgs/acme/clusters/c1/command":
			asked = true
			w.Write([]byte(waitingCluster)) //nolint:errcheck
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	out, err := run(t, "", "cluster", "command", "prod-1")
	if err != nil {
		t.Fatal(err)
	}
	if !asked {
		t.Error("no new command was asked for")
	}
	want := strings.Replace(serverBlock, "Valid until 15:04 UTC, for", "Valid until 15:04 UTC tomorrow, for", 1)
	if !strings.Contains(out, want) {
		t.Errorf("output = %q, want %q", out, want)
	}
}

func TestCommandRefusedPrintsTheAPISentence(t *testing.T) {
	const refusal = "An installation is running on this cluster. Wait for it to end."
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/clusters":
			w.Write([]byte(oneCluster)) //nolint:errcheck
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orgs/acme/clusters/c1/command":
			w.WriteHeader(http.StatusPaymentRequired)
			w.Write([]byte(`{"error":"` + refusal + `"}`)) //nolint:errcheck
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	_, err := run(t, "", "cluster", "command", "prod-1")
	if err == nil || err.Error() != refusal {
		t.Fatalf("got %v", err)
	}
}

func TestInstallCleansWhatTheAPISent(t *testing.T) {
	fixClock(t, time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC))
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/clusters":
			w.Write([]byte(oneCluster)) //nolint:errcheck
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orgs/acme/clusters/c1/command":
			w.Write([]byte(`{"id":"c1","name":"prod-1","status":"pending","stage":"waiting_server","install":{` + //nolint:errcheck
				`"command":"curl -fsSL https://goship.sh/install/abc123\u001b[8m | sudo sh","expires_at":"2026-12-17T15:04:00Z",` +
				`"goship_address":"198.51.100.7","ports":[{"port":22,"from":"198.51.100.7\u001b[1A","purpose":"SSH\u0007"},{"port":80,"from":"anywhere","purpose":"apps"}]}}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	out, err := run(t, "", "cluster", "command", "prod-1")
	if err != nil {
		t.Fatal(err)
	}
	noControl(t, out)
	for _, want := range []string{"  curl -fsSL https://goship.sh/install/abc123 | sudo sh\n", "22 to 198.51.100.7; 80 to everyone."} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%q", want, out)
		}
	}
}
