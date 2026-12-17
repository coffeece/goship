package cli

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coffeece/goship/internal/portal"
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
	want := strings.Replace(serverBlock, "Valid until 15:04 UTC, for", "Valid until 15:04 UTC tomorrow, for", 1) +
		"Follow it: goship cluster info prod-1\n"
	if !strings.HasSuffix(out, want) {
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

// installCluster is a waiting cluster whose install carries command.
func installCluster(command string) string {
	return strings.Replace(waitingCluster, `"command":"curl -fsSL https://goship.sh/install/abc123 | sudo sh"`, `"command":"`+command+`"`, 1)
}

// The --ip line extends a piped `sudo sh` only; another wording of the command
// would make it a broken line.
func TestInstallOffersIPOnlyForAPipeToSudoSh(t *testing.T) {
	fixClock(t, time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC))
	for _, tc := range []struct{ command, want string }{
		{"curl -fsSL https://goship.sh/install/abc123 | sudo sh  ", "from: curl -fsSL https://goship.sh/install/abc123 | sudo sh -s -- --ip <address>\n"},
		{"curl -fsSL https://goship.sh/install/abc123 -o /tmp/i && sudo sh /tmp/i", ""},
	} {
		var c portal.Cluster
		if err := json.Unmarshal([]byte(installCluster(tc.command)), &c); err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		printInstall(&out, &c)
		got := out.String()
		if !strings.Contains(got, "Valid until") {
			t.Errorf("%q: no block:\n%s", tc.command, got)
		}
		if tc.want == "" && strings.Contains(got, "--ip") || tc.want != "" && !strings.HasSuffix(got, tc.want) {
			t.Errorf("%q:\n%s", tc.command, got)
		}
	}
}

func TestInstallSaysUntilWhen(t *testing.T) {
	var c portal.Cluster
	if err := json.Unmarshal([]byte(waitingCluster), &c); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		now  time.Time
		want string
	}{
		{time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC), "Valid until 15:04 UTC, for one server.\n"},
		{time.Date(2026, 12, 16, 20, 0, 0, 0, time.UTC), "Valid until 15:04 UTC tomorrow, for one server.\n"},
		{time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC), "Valid until 2026-12-17 15:04 UTC, for one server.\n"},
	} {
		fixClock(t, tc.now)
		var out strings.Builder
		printInstall(&out, &c)
		if !strings.Contains(out.String(), tc.want) {
			t.Errorf("now %s: %q, want %q", tc.now, out.String(), tc.want)
		}
	}
}
