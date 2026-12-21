package cli

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

const twoClusters = `[{"id":"c-goship","name":"goship","type":"kubernetes","status":"active","shared":true,"namespaced":true},
                      {"id":"n1","name":"vulcan","type":"vps","status":"active","host":"203.0.113.5"}]`

// An organization runs on its own clusters and on GoShip's shared one; the
// listing shows both and says which is which.
func TestClustersListsSharedAndOwn(t *testing.T) {
	var gotPath string
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Write([]byte(twoClusters)) //nolint:errcheck
	})
	out, err := run(t, "", "clusters")
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/api/v1/orgs/acme/clusters" {
		t.Errorf("path = %q", gotPath)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 || strings.Join(strings.Fields(lines[0]), " ") != "ID NAME TYPE STATUS HOST SHARED" {
		t.Fatalf("output = %q", out)
	}
	for _, tc := range []struct{ name, shared string }{{"goship", "true"}, {"vulcan", "false"}} {
		found := false
		for _, l := range lines[1:] {
			f := strings.Fields(l)
			if len(f) == 6 && f[1] == tc.name {
				found = true
				if f[5] != tc.shared {
					t.Errorf("%s: SHARED = %q, want %q", tc.name, f[5], tc.shared)
				}
			}
		}
		if !found {
			t.Errorf("missing %s:\n%s", tc.name, out)
		}
	}
}

// An organization whose clusters the caller's role cannot see is skipped with
// a note instead of failing the listing of the others.
func TestClustersAllSkipsAForbiddenOrg(t *testing.T) {
	stubAPI(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/orgs":
			w.Write([]byte(`[{"id":"1","slug":"acme"},{"id":"2","slug":"globex"}]`)) //nolint:errcheck
		case "/api/v1/orgs/acme/clusters":
			w.Write([]byte(twoClusters)) //nolint:errcheck
		case "/api/v1/orgs/globex/clusters":
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"error":"not for you"}`)) //nolint:errcheck
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	})
	t.Setenv("GOSHIP_ORG", "")

	out, stderr, err := runWithStderr(t, context.Background(), strings.NewReader(""), "clusters", "-A")
	if err != nil {
		t.Fatal(err)
	}
	if got := sectionHeaders(out); len(got) != 1 || got[0] != "acme" || !strings.Contains(out, "vulcan") {
		t.Errorf("sections = %q\n%s", got, out)
	}
	if !strings.Contains(stderr, "Skipping globex: your role there cannot see this.") {
		t.Errorf("stderr = %q", stderr)
	}
}

// The moved commands are hidden but still answer help, with a line that says
// where they went.
func TestHelpForAMovedNodeCommandSaysWhereItWent(t *testing.T) {
	for _, name := range []string{"node", "nodes"} {
		out, err := run(t, "", "help", name)
		if err != nil || !strings.Contains(out, "moved: use goship cluster") {
			t.Errorf("help %s = %q, %v", name, out, err)
		}
	}
}

// Every way of spelling a node command says where it went and exits 2,
// without running anything.
func TestNodeCommandPointsToCluster(t *testing.T) {
	for _, args := range [][]string{
		{"node"},
		{"nodes"},
		{"node", "create", "n1", "--cloud", "acme-do", "--region", "nyc3"},
		{"node", "rm", "n1", "--destroy-server", "--yes"},
		{"--org", "acme", "nodes", "--all"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
				t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			})
			out, stderr, err := runWithStderr(t, context.Background(), strings.NewReader(""), args...)
			var code ExitCode
			if !errors.As(err, &code) || code != 2 {
				t.Fatalf("err = %v, want exit code 2", err)
			}
			if strings.TrimSpace(stderr) != `node commands are now "goship cluster …"` {
				t.Errorf("stderr = %q", stderr)
			}
			if out != "" {
				t.Errorf("stdout = %q, want nothing", out)
			}
		})
	}
}

func TestClusterInfoResolvesTheName(t *testing.T) {
	var calls []string
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.Path)
		switch r.URL.Path {
		case "/api/v1/orgs/acme/clusters":
			w.Write([]byte(twoClusters)) //nolint:errcheck
		case "/api/v1/orgs/acme/clusters/n1":
			w.Write([]byte(`{"id":"n1","name":"vulcan","type":"vps","status":"resizing","stage":"stopping","resize_message":"Back in a few minutes."}`)) //nolint:errcheck
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	out, err := run(t, "", "cluster", "info", "vulcan")
	if err != nil {
		t.Fatal(err)
	}
	if calls[len(calls)-1] != "/api/v1/orgs/acme/clusters/n1" {
		t.Errorf("calls = %q", calls)
	}
	for _, want := range []string{"vulcan", "Resize stage: stopping", "Back in a few minutes."} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
}

// Org-level: a cluster needs no project, even when the org has several and
// none is selected.
func TestClusterCommandsNeedNoProject(t *testing.T) {
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/orgs/acme/clusters":
			w.Write([]byte(twoClusters)) //nolint:errcheck
		case "/api/v1/orgs/acme/clusters/n1":
			w.Write([]byte(`{"id":"n1","name":"vulcan"}`)) //nolint:errcheck
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})
	t.Setenv("GOSHIP_PROJECT", "")
	t.Setenv("GOSHIP_ENVIRONMENT", "")
	for _, args := range [][]string{{"clusters"}, {"cluster", "info", "n1"}} {
		if _, err := run(t, "", args...); err != nil {
			t.Errorf("%v: %v", args, err)
		}
	}
}

func TestClusterRmDestroySendsFlag(t *testing.T) {
	var body map[string]any
	var deleted string
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Write([]byte(twoClusters)) //nolint:errcheck
			return
		}
		deleted = r.Method + " " + r.URL.Path
		json.NewDecoder(r.Body).Decode(&body) //nolint:errcheck
	})

	out, stderr, err := runWithStderr(t, context.Background(), strings.NewReader("y\n"), "cluster", "rm", "vulcan", "--destroy-server")
	if err != nil {
		t.Fatal(err)
	}
	if deleted != "DELETE /api/v1/orgs/acme/clusters/n1" || body["destroy_server"] != true {
		t.Errorf("request = %s %v", deleted, body)
	}
	if !strings.Contains(stderr, `Disconnect cluster "vulcan" of acme and destroy its machine at the cloud provider?`) {
		t.Errorf("confirmation should name the destroy: %q", stderr)
	}
	if !strings.Contains(out, "Cluster vulcan is being removed; its machine will be destroyed — `goship clusters` shows when it is gone.") {
		t.Errorf("result should say the destroy is underway, not done: %q", out)
	}
}

func TestClusterRmDestroySurfacesAPIMessage(t *testing.T) {
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Write([]byte(twoClusters)) //nolint:errcheck
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":"destroying the machine needs the digitalocean account connected"}`)) //nolint:errcheck
	})

	_, err := run(t, "y\n", "cluster", "rm", "n1", "--destroy-server")
	if err == nil || err.Error() != "destroying the machine needs the digitalocean account connected" {
		t.Errorf("err = %v", err)
	}
}

func TestClusterResizeYesSkipsPrompt(t *testing.T) {
	var body map[string]any
	var path string
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Write([]byte(twoClusters)) //nolint:errcheck
			return
		}
		path = r.URL.Path
		json.NewDecoder(r.Body).Decode(&body) //nolint:errcheck
		w.WriteHeader(http.StatusAccepted)
		w.Write([]byte(`{"id":"n1","name":"vulcan","status":"resizing"}`)) //nolint:errcheck
	})

	out, stderr, err := runWithStderr(t, context.Background(), strings.NewReader(""), "--yes", "cluster", "resize", "vulcan", "--size", "e2-standard-4")
	if err != nil {
		t.Fatal(err)
	}
	if stderr != "" {
		t.Errorf("--yes should not prompt: %q", stderr)
	}
	if path != "/api/v1/orgs/acme/clusters/n1/resize" || body["size"] != "e2-standard-4" {
		t.Errorf("request = %s %v", path, body)
	}
	if !strings.Contains(out, "Cluster vulcan is resizing to e2-standard-4. Follow it with `goship cluster info vulcan`.") {
		t.Errorf("output = %q", out)
	}
}

func TestClusterResizeShowsReconnectMessage(t *testing.T) {
	const msg = "Reconnect your Google Cloud account to let GoShip resize machines."
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Write([]byte(twoClusters)) //nolint:errcheck
			return
		}
		w.WriteHeader(http.StatusConflict)
		w.Write([]byte(`{"error":"` + msg + `","code":"reconnect_required"}`)) //nolint:errcheck
	})
	_, err := run(t, "", "--yes", "cluster", "resize", "vulcan", "--size", "x")
	want := strings.TrimSuffix(msg, ".") + ". Reconnect it from the dashboard: "
	if err == nil || !strings.HasPrefix(err.Error(), want) || !strings.HasSuffix(err.Error(), "/orgs/acme/clusters/n1/resize") {
		t.Errorf("error = %v, want prefix %q and the cluster's resize page", err, want)
	}
}

func TestClusterSizesMarksCurrent(t *testing.T) {
	var sizesPath string
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/sizes") {
			sizesPath = r.URL.Path
			w.Write([]byte(`[{"slug":"e2-small","vcpu":2,"memory_mb":2048,"disk_gb":20,"current":true},{"slug":"e2-standard-4","vcpu":4,"memory_mb":16384,"disk_gb":20}]`)) //nolint:errcheck
			return
		}
		w.Write([]byte(twoClusters)) //nolint:errcheck
	})
	out, err := run(t, "", "cluster", "sizes", "vulcan")
	if err != nil {
		t.Fatal(err)
	}
	if sizesPath != "/api/v1/orgs/acme/clusters/n1/sizes" {
		t.Errorf("path = %q", sizesPath)
	}
	if !strings.Contains(out, "CURRENT") || !strings.Contains(out, "e2-standard-4") {
		t.Errorf("output = %q", out)
	}
	for l := range strings.SplitSeq(out, "\n") {
		if strings.Contains(l, "e2-small") && !strings.Contains(l, "current") {
			t.Errorf("current size is not marked: %q", l)
		}
	}
}

// infoAPI answers `cluster info prod-1` with the cluster read given.
func infoAPI(t *testing.T, cluster string) {
	t.Helper()
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/orgs/acme/clusters":
			w.Write([]byte(oneCluster)) //nolint:errcheck
		case "/api/v1/orgs/acme/clusters/c1":
			w.Write([]byte(cluster)) //nolint:errcheck
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})
}

const failedCluster = `{"id":"c1","name":"prod-1","type":"vps","status":"error","host":"203.0.113.10","port":22,"stage":"installing_k3s",` +
	`"failure_code":"install_failed","error_message":"Kubernetes did not install. Try again.","failure_details":"k3s: exit 1\nsee the journal",` +
	`"by_command":true,"can_retry":true,"can_new_command":true,` +
	`"server":{"vcpu":4,"memory_mib":8000,"disk_gib":160,"disk_free_gib":120,"system":"Ubuntu 24.04","arch":"amd64"}}`

func TestInfoShowsTheFailureItsWayOutAndDetails(t *testing.T) {
	infoAPI(t, failedCluster)
	const lines = "Failure: install_failed\nKubernetes did not install. Try again.\n" +
		"Try again: goship cluster retry prod-1\nNew command: goship cluster command prod-1\n"

	out, err := run(t, "", "cluster", "info", "prod-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{lines, "Server: 203.0.113.10:22, 4 vCPU, 7.8 GB of memory, 160 GB of disk, Ubuntu 24.04\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "k3s: exit 1") {
		t.Errorf("details only with --details:\n%s", out)
	}

	out, err = run(t, "", "cluster", "info", "prod-1", "--details")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, lines) || !strings.Contains(out, "k3s: exit 1\nsee the journal\n") {
		t.Errorf("output = %q", out)
	}
}

// The way out is offered only when the API says this caller may take it.
func TestInfoOffersOnlyWhatTheCallerMayDo(t *testing.T) {
	infoAPI(t, strings.NewReplacer(`"can_retry":true,"can_new_command":true,`, ``, `"host":"203.0.113.10","port":22,`, ``).Replace(failedCluster))

	out, err := run(t, "", "cluster", "info", "prod-1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Failure: install_failed\nKubernetes did not install. Try again.\n") {
		t.Errorf("output = %q", out)
	}
	if strings.Contains(out, "Try again:") || strings.Contains(out, "New command:") {
		t.Errorf("offers what the caller may not do:\n%s", out)
	}
	if !strings.Contains(out, "Server: 4 vCPU, 7.8 GB of memory, 160 GB of disk, Ubuntu 24.04\n") {
		t.Errorf("server line without a host = %q", out)
	}
}

func TestShowIsInfo(t *testing.T) {
	infoAPI(t, failedCluster)

	info, err := run(t, "", "cluster", "info", "prod-1")
	if err != nil {
		t.Fatal(err)
	}
	show, err := run(t, "", "cluster", "show", "prod-1")
	if err != nil {
		t.Fatal(err)
	}
	if show != info {
		t.Errorf("show = %q\ninfo = %q", show, info)
	}
}

func TestInfoShowsAWaitingClustersCommand(t *testing.T) {
	fixClock(t, time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC))

	t.Run("waiting", func(t *testing.T) {
		infoAPI(t, waitingCluster)
		out, err := run(t, "", "cluster", "info", "prod-1")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(out, serverBlock) || strings.Contains(out, "Failure:") {
			t.Errorf("output = %q", out)
		}
	})

	t.Run("its checks failed", func(t *testing.T) {
		infoAPI(t, strings.Replace(waitingCluster, `"by_command":true,`,
			`"by_command":true,"failure_code":"not_enough_memory","error_message":"The server has 1 GB of memory; it needs 2 GB.","failure_details":"memory: 1024 MiB",`, 1))
		const fix = "Failure: not_enough_memory\nThe server has 1 GB of memory; it needs 2 GB.\nFix what is listed and run the command again.\n"
		want := fix + serverBlock

		out, err := run(t, "", "cluster", "info", "prod-1")
		if err != nil {
			t.Fatal(err)
		}
		if pointed := fix + "Details: goship cluster info prod-1 --details\n" + serverBlock; !strings.Contains(out, pointed) || strings.Contains(out, "memory: 1024 MiB") {
			t.Errorf("output = %q, want %q", out, pointed)
		}
		out, err = run(t, "", "cluster", "info", "prod-1", "--details")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, want) || !strings.Contains(out, "memory: 1024 MiB\n") {
			t.Errorf("output = %q", out)
		}
	})

	t.Run("its command expired", func(t *testing.T) {
		infoAPI(t, `{"id":"c1","name":"prod-1","status":"pending","stage":"waiting_server","by_command":true,"can_new_command":true}`)
		out, err := run(t, "", "cluster", "info", "prod-1")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "The command expired. Get a new one: goship cluster command prod-1\n") {
			t.Errorf("output = %q", out)
		}
	})

	t.Run("the caller may not manage it", func(t *testing.T) {
		infoAPI(t, `{"id":"c1","name":"prod-1","status":"pending","stage":"waiting_server","by_command":true}`)
		out, err := run(t, "", "cluster", "info", "prod-1")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out, "command") || strings.Contains(out, "Run this") {
			t.Errorf("output = %q", out)
		}
	})
}

// hostileCluster is a failed cluster whose server tried to drive the
// terminal of whoever reads what it reported.
const hostileCluster = `{"id":"c1","name":"prod-1","type":"vps","status":"error","host":"203.0.113.10\u001b[1A","port":22,"stage":"installing_k3s",` +
	`"failure_code":"install_failed\u001b[2K","error_message":"Kubernetes did not install.\u001b]0;owned\u0007 Try again.",` +
	`"failure_details":"\u001b[2J\u001b]0;owned\u0007line one\nline two","can_retry":true,` +
	`"server":{"vcpu":4,"memory_mib":8192,"disk_gib":160,"disk_free_gib":120,"system":"Ubuntu\u001b[31m 24.04","arch":"amd64\u009b"}}`

// noControl fails the test if out holds an ESC, a BEL or a C1 CSI.
func noControl(t *testing.T, out string) {
	t.Helper()
	if strings.ContainsAny(out, "\x1b\x07\u009b") {
		t.Errorf("control characters reached the terminal: %q", out)
	}
}

func TestInfoCleansWhatTheServerReported(t *testing.T) {
	infoAPI(t, hostileCluster)

	out, err := run(t, "", "cluster", "info", "prod-1", "--details")
	if err != nil {
		t.Fatal(err)
	}
	noControl(t, out)
	for _, want := range []string{"\nline one\nline two\n", "Ubuntu 24.04", "Failure: install_failed\n", "Kubernetes did not install. Try again.\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%q", want, out)
		}
	}
}

// -o json is left as the API sent it: the encoder escapes control characters.
func TestInfoAsJSONKeepsWhatTheServerReported(t *testing.T) {
	infoAPI(t, hostileCluster)

	out, err := run(t, "", "cluster", "info", "prod-1", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		FailureDetails string `json:"failure_details"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if got.FailureDetails != "\x1b[2J\x1b]0;owned\x07line one\nline two" {
		t.Errorf("failure_details = %q", got.FailureDetails)
	}
}

func TestInfoDropsBidiControlsFromTheDetails(t *testing.T) {
	infoAPI(t, strings.Replace(failedCluster, `"failure_details":"k3s: exit 1\nsee the journal"`, `"failure_details":"abc\u202edef"`, 1))

	out, err := run(t, "", "cluster", "info", "prod-1", "--details")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "\nabcdef\n") || strings.ContainsRune(out, '\u202e') {
		t.Errorf("output = %q", out)
	}
}

// A server that failed its checks leaves the cluster waiting; what to do next
// depends on whether a command is on show and whether the caller may get one.
func TestInfoWaitingClusterWhoseChecksFailed(t *testing.T) {
	fixClock(t, time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC))
	const failed = `"failure_code":"not_enough_memory","error_message":"The server has 1 GB of memory; it needs 2 GB.",`
	const reason = "Failure: not_enough_memory\nThe server has 1 GB of memory; it needs 2 GB.\n"
	for _, tc := range []struct {
		name, cluster, want string
		not                 []string
	}{
		{"a command on show", strings.Replace(waitingCluster, `"by_command":true,`, `"by_command":true,`+failed, 1),
			reason + "Fix what is listed and run the command again.\n" + serverBlock, nil},
		{"no command, may get one", `{"id":"c1","name":"prod-1","status":"pending","stage":"waiting_server",` + failed + `"can_new_command":true}`,
			reason + "Fix what is listed, then get a new command and run it: goship cluster command prod-1\n",
			[]string{"The command expired", "run the command again"}},
		{"no command, may not get one", `{"id":"c1","name":"prod-1","status":"pending","stage":"waiting_server",` + failed[:len(failed)-1] + `}`,
			reason, []string{"Fix what", "command"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			infoAPI(t, tc.cluster)
			out, err := run(t, "", "cluster", "info", "prod-1")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasSuffix(out, tc.want) {
				t.Errorf("output = %q, want it to end with %q", out, tc.want)
			}
			for _, not := range tc.not {
				if strings.Contains(out, not) {
					t.Errorf("output = %q, has %q", out, not)
				}
			}
		})
	}
}

// Someone following an installation with info sees where it got to, in the
// words the follow uses.
func TestInfoShowsTheStageOfAnInstallation(t *testing.T) {
	fixClock(t, time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC))
	for _, tc := range []struct{ name, cluster, want string }{
		{"checking", `{"id":"c1","name":"prod-1","status":"pending","stage":"checking_server"}`, "Stage: Checking the server\n"},
		{"installing", `{"id":"c1","name":"prod-1","status":"provisioning","stage":"installing_k3s",` +
			`"server":{"vcpu":4,"memory_mib":8192,"disk_gib":160,"system":"Ubuntu 24.04"}}`,
			"Server: 4 vCPU, 8.0 GB of memory, 160 GB of disk, Ubuntu 24.04\nStage: Installing Kubernetes\n"},
		{"a cloud machine", `{"id":"c1","name":"prod-1","status":"creating","stage":"creating_machine"}`, "Stage: Creating the machine\n"},
		{"an unknown stage, cleaned", `{"id":"c1","name":"prod-1","status":"provisioning","stage":"tuning\u001b[2K"}`, "Stage: tuning\n"},
		{"waiting", waitingCluster, "Stage: Waiting for your server\n" + serverBlock},
	} {
		t.Run(tc.name, func(t *testing.T) {
			infoAPI(t, tc.cluster)
			out, err := run(t, "", "cluster", "info", "prod-1")
			if err != nil {
				t.Fatal(err)
			}
			noControl(t, out)
			if !strings.Contains(out, tc.want) {
				t.Errorf("output = %q, want %q", out, tc.want)
			}
		})
	}

	for _, tc := range []struct{ name, cluster string }{
		{"active", `{"id":"c1","name":"prod-1","status":"active","stage":"measuring"}`},
		{"failed", failedCluster},
		{"resizing", `{"id":"c1","name":"prod-1","status":"resizing","stage":"stopping"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			infoAPI(t, tc.cluster)
			out, err := run(t, "", "cluster", "info", "prod-1")
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(out, "\nStage:") {
				t.Errorf("output = %q", out)
			}
		})
	}

	infoAPI(t, `{"id":"c1","name":"prod-1","status":"provisioning","stage":"installing_k3s"}`)
	out, err := run(t, "", "cluster", "info", "prod-1", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "Stage:") || !strings.Contains(out, `"stage": "installing_k3s"`) {
		t.Errorf("json = %q", out)
	}
}

// After `cluster command` on a failed or an active cluster, the API answers
// the command while the status stays: info shows it, and offers no new one
// that would replace it.
func TestInfoShowsACommandWhateverTheStatus(t *testing.T) {
	fixClock(t, time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC))
	for _, tc := range []struct{ name, cluster string }{
		{"failed", strings.Replace(failedCluster, `"by_command":true,`, `"by_command":true,"install":`+serverInstall+`,`, 1)},
		{"active", `{"id":"c1","name":"prod-1","type":"vps","status":"active","host":"203.0.113.10","can_new_command":true,"install":` + serverInstall + `}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			infoAPI(t, tc.cluster)
			out, err := run(t, "", "cluster", "info", "prod-1")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out, serverBlock) {
				t.Errorf("output = %q, want the command block", out)
			}
			if strings.Contains(out, "goship cluster command") {
				t.Errorf("offers a new command while one is on show:\n%s", out)
			}
		})
	}
}

// The sentence names the first failed check; the others are in the details,
// which info points at.
func TestInfoPointsAtTheDetails(t *testing.T) {
	fixClock(t, time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC))
	const failed = `"failure_code":"not_enough_memory","error_message":"The server has 1 GB of memory; it needs 2 GB.","failure_details":"FAIL memory\nFAIL disk",`
	const reason = "Failure: not_enough_memory\nThe server has 1 GB of memory; it needs 2 GB.\n"
	const pointer = "Details: goship cluster info prod-1 --details\n"
	for _, tc := range []struct{ name, cluster, want string }{
		{"failed", failedCluster, "Kubernetes did not install. Try again.\n" +
			"Try again: goship cluster retry prod-1\nNew command: goship cluster command prod-1\n" + pointer},
		{"waiting with a command", strings.Replace(waitingCluster, `"by_command":true,`, `"by_command":true,`+failed, 1),
			reason + "Fix what is listed and run the command again.\n" + pointer + serverBlock},
		{"waiting without a command", `{"id":"c1","name":"prod-1","status":"pending","stage":"waiting_server",` + failed + `"can_new_command":true}`,
			reason + "Fix what is listed, then get a new command and run it: goship cluster command prod-1\n" + pointer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			infoAPI(t, tc.cluster)
			out, err := run(t, "", "cluster", "info", "prod-1")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasSuffix(out, tc.want) {
				t.Errorf("output = %q, want it to end with %q", out, tc.want)
			}
			out, err = run(t, "", "cluster", "info", "prod-1", "--details")
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(out, "Details:") {
				t.Errorf("--details points at itself:\n%s", out)
			}
		})
	}

	infoAPI(t, `{"id":"c1","name":"prod-1","status":"error","failure_code":"install_failed","error_message":"Kubernetes did not install."}`)
	out, err := run(t, "", "cluster", "info", "prod-1")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "Details:") {
		t.Errorf("points at details there are none of:\n%s", out)
	}
}

const managedCluster = `{"id":"c1","name":"prod","type":"managed","status":"active","host":"203.0.113.9","cloud_provider":"gcp",` +
	`"cloud_region":"southamerica-east1-a","cloud_size":"e2-standard-2","node_count":2,"node_min":2,"node_max":4,"nodes_ready":2,` +
	`"kubernetes_version":"1.36.4-gke.200","can_scale":true,"cloud_cluster_id":"goship-prod","health_code":"unreachable"}`

func TestClusterInfoOfAManagedCluster(t *testing.T) {
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/orgs/acme/clusters":
			w.Write([]byte(managedClusters)) //nolint:errcheck
		case "/api/v1/orgs/acme/clusters/c1":
			w.Write([]byte(managedCluster)) //nolint:errcheck
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})

	out, err := run(t, "", "cluster", "info", "prod")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		"kubernetes (gcp)",
		"Provider: Google Cloud\n", "Region: southamerica-east1-a\n", "Machine type: e2-standard-2\n",
		"Nodes: 2 of 2 ready, scales to 4\n", "Kubernetes: 1.36.4-gke.200\n", "Name at the provider: goship-prod\n",
		"Health: GoShip cannot reach this cluster right now.\n",
	} {
		if !strings.Contains(out, s) {
			t.Errorf("missing %q:\n%s", s, out)
		}
	}

	out, err = run(t, "", "cluster", "info", "prod", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	var want map[string]any
	json.Unmarshal([]byte(managedCluster), &want) //nolint:errcheck
	for k, v := range want {
		if got[k] != v {
			t.Errorf("json %s = %v, want %v", k, got[k], v)
		}
	}
}

// A machine's info has none of a managed cluster's lines.
func TestClusterInfoOfAMachineHasNoManagedLines(t *testing.T) {
	infoAPI(t, `{"id":"c1","name":"prod-1","type":"vps","status":"active","cloud_provider":"gcp","cloud_region":"southamerica-east1","cloud_size":"e2-medium"}`)
	out, err := run(t, "", "cluster", "info", "prod-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"Provider:", "Nodes:", "Kubernetes:", "Health:", "kubernetes ("} {
		if strings.Contains(out, s) {
			t.Errorf("unexpected %q:\n%s", s, out)
		}
	}
}

func TestClustersShowAManagedClusterAsKubernetes(t *testing.T) {
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"id":"c1","name":"prod","type":"managed","status":"active","cloud_provider":"gcp"},` + //nolint:errcheck
			`{"id":"c2","name":"other","type":"managed","status":"active"},{"id":"n1","name":"vulcan","type":"vps","status":"active"}]`))
	})
	out, err := run(t, "", "clusters")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range [][]string{{"prod", "kubernetes (gcp)"}, {"other", "managed"}, {"vulcan", "vps"}} {
		found := false
		for l := range strings.SplitSeq(out, "\n") {
			if strings.Contains(l, " "+want[0]+" ") && strings.Contains(l, " "+want[1]+" ") {
				found = true
			}
		}
		if !found {
			t.Errorf("no row %v:\n%s", want, out)
		}
	}

	out, err = run(t, "", "clusters", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"type": "managed"`) || strings.Contains(out, "kubernetes (") {
		t.Errorf("json = %s", out)
	}
}

// rmAPI answers the cluster list and records the removal's method, path and body.
func rmAPI(t *testing.T, list string, deleted *string, body *map[string]any) {
	t.Helper()
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/clusters":
			w.Write([]byte(list)) //nolint:errcheck
		case r.Method == http.MethodDelete:
			*deleted = r.Method + " " + r.URL.Path
			json.NewDecoder(r.Body).Decode(body) //nolint:errcheck
			w.WriteHeader(http.StatusAccepted)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})
}

func TestClusterRemoveOfAManagedClusterAsksAndSendsDestroy(t *testing.T) {
	var deleted string
	var body map[string]any
	rmAPI(t, managedClusters, &deleted, &body)

	out, stderr, err := runWithStderr(t, context.Background(), strings.NewReader("y\n"), "cluster", "rm", "prod")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr, `Remove cluster "prod" of acme? This deletes it in your Google Cloud account, with its load balancer and disks. [y/N]`) {
		t.Errorf("stderr = %q", stderr)
	}
	if deleted != "DELETE /api/v1/orgs/acme/clusters/c1" || body["destroy_server"] != true {
		t.Errorf("request = %s %v", deleted, body)
	}
	if !strings.Contains(out, "Cluster prod is being deleted in your Google Cloud account; this can take up to half an hour. `goship clusters` shows when it is gone.") {
		t.Errorf("out = %q", out)
	}
}

func TestClusterRemoveOfAManagedClusterNeedsDestroyServerWhenNotAsked(t *testing.T) {
	var deleted string
	var body map[string]any
	rmAPI(t, managedClusters, &deleted, &body)

	_, err := run(t, "", "--yes", "cluster", "rm", "prod")
	want := "removing cluster prod deletes it in your Google Cloud account, with its load balancer and disks; add --destroy-server to remove it without being asked"
	if err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
	if deleted != "" {
		t.Errorf("removed without --destroy-server: %s", deleted)
	}

	if _, err := run(t, "", "--yes", "cluster", "rm", "prod", "--destroy-server"); err != nil {
		t.Fatal(err)
	}
	if deleted != "DELETE /api/v1/orgs/acme/clusters/c1" || body["destroy_server"] != true {
		t.Errorf("request = %s %v", deleted, body)
	}
}

func TestClusterRemoveOfAMachineIsUnchanged(t *testing.T) {
	var deleted string
	var body map[string]any
	rmAPI(t, managedClusters, &deleted, &body)

	out, stderr, err := runWithStderr(t, context.Background(), strings.NewReader("y\n"), "cluster", "rm", "vulcan")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr, `Disconnect cluster "vulcan" of acme? [y/N]`) {
		t.Errorf("stderr = %q", stderr)
	}
	if deleted != "DELETE /api/v1/orgs/acme/clusters/n1" || body["destroy_server"] != false {
		t.Errorf("request = %s %v", deleted, body)
	}
	if !strings.Contains(out, "Cluster vulcan disconnected.") {
		t.Errorf("out = %q", out)
	}

	deleted = ""
	if _, err := run(t, "", "--yes", "cluster", "rm", "vulcan"); err != nil || deleted == "" {
		t.Errorf("--yes on a machine: err = %v, deleted = %q", err, deleted)
	}
}

const needsUpdateSentence = "Your Google Cloud connection does not allow Kubernetes clusters yet. On the Add cluster page, choose this account and Kubernetes, run by Google Cloud, to update it; if the page offers no update, reconnect it in Settings, Cloud accounts. Then try again."

// An installation Google refused for the connection's permissions says how
// to give them from the terminal, after the API's own sentence.
func TestClusterInfoOfAClusterWhoseConnectionNeedsTheKubernetesUpdate(t *testing.T) {
	for _, provider := range []string{"gcp", "aws"} {
		stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/orgs/acme/clusters":
				w.Write([]byte(managedClusters)) //nolint:errcheck
			case "/api/v1/orgs/acme/clusters/c1":
				w.Write([]byte(`{"id":"c1","name":"prod","type":"managed","status":"error","cloud_provider":"` + provider + `","failure_code":"account_needs_update",` + //nolint:errcheck
					`"error_message":"` + needsUpdateSentence + `","can_retry":true}`))
			default:
				t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			}
		})
		out, err := run(t, "", "cluster", "info", "prod")
		if err != nil {
			t.Fatal(err)
		}
		const hint = "Update the connection from the terminal: goship cloud connect gcp --kubernetes\n"
		want := "Failure: account_needs_update\n" + needsUpdateSentence + "\n"
		if provider == "gcp" {
			want += hint
		}
		if !strings.Contains(out, want+"Try again: goship cluster retry prod\n") {
			t.Errorf("%s: output:\n%s", provider, out)
		}
		if provider != "gcp" && strings.Contains(out, "cloud connect gcp") {
			t.Errorf("%s: a Google hint on another provider:\n%s", provider, out)
		}
	}
}

// A removal that stopped halfway names what is left and is done again with rm.
func TestClusterInfoOfAManagedClusterWhoseRemovalFailed(t *testing.T) {
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/orgs/acme/clusters":
			w.Write([]byte(managedClusters)) //nolint:errcheck
		case "/api/v1/orgs/acme/clusters/c1":
			w.Write([]byte(`{"id":"c1","name":"prod","type":"managed","status":"error","cloud_provider":"gcp","failure_code":"removal_failed",` + //nolint:errcheck
				`"error_message":"GoShip could not delete everything.","failure_details":"disk pvc-1\nload balancer a1"}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})
	out, err := run(t, "", "cluster", "info", "prod", "--details")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"Failure: removal_failed\nGoShip could not delete everything.\n", "Remove again: goship cluster rm prod\n", "disk pvc-1\nload balancer a1"} {
		if !strings.Contains(out, s) {
			t.Errorf("missing %q:\n%s", s, out)
		}
	}
}
