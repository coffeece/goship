package mcptools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// clustersAPI is an organization with GoShip's shared cluster, one machine of
// its own and a connected DigitalOcean account.
func clustersAPI(t *testing.T, record func(r *http.Request, body string)) string {
	t.Helper()
	return api(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodGet || !strings.HasSuffix(r.URL.Path, "/clusters") && !strings.HasSuffix(r.URL.Path, "/cloud-accounts") {
			record(r, string(b))
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/orgs/acme/clusters":
			w.Write([]byte(`[{"id":"c-goship","name":"goship","type":"kubernetes","shared":true},{"id":"c-home","name":"vulcan","type":"vps","status":"active"}]`)) //nolint:errcheck
		case "GET /api/v1/orgs/acme/cloud-accounts":
			w.Write([]byte(`[{"id":"acc-do","provider":"digitalocean","label":"prod-do"}]`)) //nolint:errcheck
		case "GET /api/v1/orgs/acme/clusters/c-home":
			w.Write([]byte(`{"id":"c-home","name":"vulcan","stage":"ready"}`)) //nolint:errcheck
		case "GET /api/v1/orgs/acme/clusters/c-home/sizes":
			w.Write([]byte(`[{"slug":"s-1vcpu-1gb","vcpu":1,"current":true},{"slug":"s-2vcpu-4gb","vcpu":2}]`)) //nolint:errcheck
		case "POST /api/v1/orgs/acme/clusters", "POST /api/v1/orgs/acme/clusters/c-home/resize":
			w.WriteHeader(http.StatusAccepted)
			w.Write([]byte(`{"id":"c-new","name":"edge","status":"provisioning"}`)) //nolint:errcheck
		case "DELETE /api/v1/orgs/acme/clusters/c-home":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
}

// Cluster tools belong to the organization: they need no project, and take a
// cluster by name or id.
func TestClusterToolsResolveTheName(t *testing.T) {
	var calls []string
	url := clustersAPI(t, func(r *http.Request, body string) {
		calls = append(calls, strings.TrimSpace(r.Method+" "+r.URL.RequestURI()+" "+body))
	})
	cs := session(t, fakeClients{url: url, token: "tok", org: "acme"}, Options{})

	res := call(t, cs, "goship_list_clusters", nil)
	var list ClusterList
	raw, _ := json.Marshal(res.StructuredContent)
	if res.IsError || json.Unmarshal(raw, &list) != nil || len(list.Clusters) != 2 || !list.Clusters[0].Shared {
		t.Errorf("list: isError=%v %s", res.IsError, raw)
	}

	for _, c := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"goship_get_cluster", map[string]any{"cluster": "vulcan"}, "GET /api/v1/orgs/acme/clusters/c-home"},
		{"goship_get_cluster", map[string]any{"cluster": "c-home"}, "GET /api/v1/orgs/acme/clusters/c-home"},
		{"goship_list_cluster_sizes", map[string]any{"cluster": "vulcan"}, "GET /api/v1/orgs/acme/clusters/c-home/sizes"},
		{"goship_resize_cluster", map[string]any{"cluster": "vulcan", "size": "s-2vcpu-4gb"}, `POST /api/v1/orgs/acme/clusters/c-home/resize {"size":"s-2vcpu-4gb"}`},
		{"goship_delete_cluster", map[string]any{"cluster": "vulcan"}, `DELETE /api/v1/orgs/acme/clusters/c-home {"destroy_server":false}`},
		{"goship_delete_cluster", map[string]any{"cluster": "vulcan", "destroy_server": true}, `DELETE /api/v1/orgs/acme/clusters/c-home {"destroy_server":true}`},
	} {
		calls = nil
		res := call(t, cs, c.tool, c.args)
		if res.IsError {
			t.Errorf("%s %v: %s", c.tool, c.args, text(res))
			continue
		}
		if len(calls) != 1 || calls[0] != c.want {
			t.Errorf("%s %v called %v, want %s", c.tool, c.args, calls, c.want)
		}
	}

	res = call(t, cs, "goship_get_cluster", map[string]any{"cluster": "nope"})
	if !res.IsError || !strings.Contains(text(res), "goship_list_clusters") {
		t.Errorf("unknown cluster: isError=%v %q", res.IsError, text(res))
	}
}

// goship_create_cluster has the CLI's two ways in, and takes exactly one.
func TestCreateClusterPaths(t *testing.T) {
	var posted []string
	url := clustersAPI(t, func(r *http.Request, body string) {
		posted = append(posted, body)
	})
	cs := session(t, fakeClients{url: url, token: "tok", org: "acme"}, Options{})

	for _, c := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"cloud account by label", map[string]any{"name": "edge", "cloud_account": "prod-do", "region": "nyc3", "size": "s-1vcpu-1gb"},
			`{"name":"edge","cloud_account_id":"acc-do","region":"nyc3","size":"s-1vcpu-1gb"}`},
		{"cloud account by provider", map[string]any{"name": "edge", "cloud_account": "digitalocean", "region": "nyc3", "size": "s-1vcpu-1gb"},
			`{"name":"edge","cloud_account_id":"acc-do","region":"nyc3","size":"s-1vcpu-1gb"}`},
		{"ssh host", map[string]any{"name": "edge", "host": "203.0.113.7", "ssh_key": "KEY"},
			`{"name":"edge","type":"vps","host":"203.0.113.7","port":22,"ssh_user":"root","ssh_key":"KEY"}`},
		{"ssh host with port and user", map[string]any{"name": "edge", "host": "203.0.113.7", "port": 2222, "ssh_user": "ubuntu", "ssh_key": "KEY"},
			`{"name":"edge","type":"vps","host":"203.0.113.7","port":2222,"ssh_user":"ubuntu","ssh_key":"KEY"}`},
		{"environments", map[string]any{"name": "edge", "host": "203.0.113.7", "ssh_key": "KEY", "environments": []string{"development", "production"}},
			`{"name":"edge","type":"vps","host":"203.0.113.7","port":22,"ssh_user":"root","ssh_key":"KEY","environments":["development","production"]}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			posted = nil
			res := call(t, cs, "goship_create_cluster", c.args)
			if res.IsError {
				t.Fatal(text(res))
			}
			var want, got map[string]any
			json.Unmarshal([]byte(c.want), &want) //nolint:errcheck
			if len(posted) != 1 || json.Unmarshal([]byte(posted[0]), &got) != nil || !jsonEqual(got, want) {
				t.Errorf("posted %v, want %s", posted, c.want)
			}
		})
	}

	for _, c := range []struct {
		name, want string
		args       map[string]any
	}{
		{"no path", "exactly one of server, cloud_account or host", map[string]any{"name": "edge"}},
		{"two paths", "exactly one of server, cloud_account or host", map[string]any{"name": "edge", "host": "h", "ssh_key": "K", "cloud_account": "prod-do"}},
		{"region without a cloud account", "region only applies with cloud_account", map[string]any{"name": "edge", "host": "h", "ssh_key": "K", "region": "nyc3"}},
		{"ssh user without a host", "ssh_user only applies with host", map[string]any{"name": "edge", "cloud_account": "prod-do", "ssh_user": "u"}},
		{"cloud without a size", "size is required with cloud_account (goship_list_cloud_sizes)", map[string]any{"name": "edge", "cloud_account": "prod-do", "region": "nyc3"}},
		{"cloud without a region", "region is required with cloud_account (goship_list_cloud_regions)", map[string]any{"name": "edge", "cloud_account": "prod-do", "size": "s"}},
		{"host without a key", "ssh_key is required with host", map[string]any{"name": "edge", "host": "h"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			posted = nil
			res := call(t, cs, "goship_create_cluster", c.args)
			if !res.IsError || !strings.Contains(text(res), c.want) || len(posted) != 0 {
				t.Errorf("isError=%v %q, posted %v; want %q", res.IsError, text(res), posted, c.want)
			}
		})
	}
}

// Connecting a Kubernetes cluster is coming soon: the tool neither offers a
// kubeconfig nor sends one.
func TestCreateClusterTakesNoKubeconfig(t *testing.T) {
	tl := toolsByName(t, Options{})["goship_create_cluster"]
	if tl == nil {
		t.Fatal("goship_create_cluster is not registered")
	}
	if _, ok := properties(t, tl)["kubeconfig"]; ok || strings.Contains(strings.ToLower(tl.Description), "kubeconfig") {
		t.Errorf("description %q, schema %s", tl.Description, schema(t, tl))
	}

	var posted []string
	url := clustersAPI(t, func(r *http.Request, body string) {
		posted = append(posted, body)
	})
	cs := session(t, fakeClients{url: url, token: "tok", org: "acme"}, Options{})
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "goship_create_cluster",
		Arguments: map[string]any{"name": "edge", "kubeconfig": "apiVersion: v1\n"}})
	if err == nil && !res.IsError || len(posted) != 0 {
		t.Errorf("err = %v, result = %v, posted %v", err, res, posted)
	}
}

// A new cluster on an account of a provider that is coming soon is the API's
// to refuse; its answer comes back as it wrote it.
func TestCreateClusterReturnsTheAPIRefusal(t *testing.T) {
	const refusal = "Hetzner Cloud is coming soon: a new cluster cannot be created on it yet"
	url := api(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/orgs/acme/cloud-accounts":
			w.Write([]byte(`[{"id":"acc-hz","provider":"hetzner","label":"hz-prod"}]`)) //nolint:errcheck
		case "POST /api/v1/orgs/acme/clusters":
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":"` + refusal + `","code":"invalid_request"}`)) //nolint:errcheck
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	cs := session(t, fakeClients{url: url, token: "tok", org: "acme"}, Options{})
	res := call(t, cs, "goship_create_cluster", map[string]any{"name": "edge", "cloud_account": "hz-prod", "region": "fsn1", "size": "cx22"})
	if !res.IsError || !strings.HasPrefix(text(res), refusal+"\n") || lastLine(text(res)) != "code: invalid_request" {
		t.Errorf("isError=%v %q", res.IsError, text(res))
	}
}

func jsonEqual(a, b map[string]any) bool {
	ra, _ := json.Marshal(a)
	rb, _ := json.Marshal(b)
	return string(ra) == string(rb)
}

// A resize the cloud account must be reconnected for links the dashboard's
// resize page for the cluster.
func TestResizeClusterPointsAtTheDashboard(t *testing.T) {
	url := api(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/orgs/acme/clusters":
			w.Write([]byte(`[{"id":"c-home","name":"vulcan"}]`)) //nolint:errcheck
		default:
			w.WriteHeader(http.StatusConflict)
			w.Write([]byte(`{"error":"reconnect the DigitalOcean account to resize","code":"reconnect_required"}`)) //nolint:errcheck
		}
	})
	cs := session(t, fakeClients{url: url, token: "tok", org: "acme"}, Options{})
	res := call(t, cs, "goship_resize_cluster", map[string]any{"cluster": "vulcan", "size": "s-2vcpu-4gb"})
	if !res.IsError || !strings.Contains(text(res), "reconnect the DigitalOcean account to resize") || !strings.Contains(text(res), "/orgs/acme/clusters/c-home/resize") {
		t.Errorf("isError=%v %q", res.IsError, text(res))
	}
}

// The hint keeps the API's answer in the chain, so the agent still gets the
// code to branch on.
func TestResizeClusterKeepsTheReconnectCode(t *testing.T) {
	url := api(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/orgs/acme/clusters":
			w.Write([]byte(`[{"id":"c-home","name":"vulcan"}]`)) //nolint:errcheck
		default:
			w.WriteHeader(http.StatusConflict)
			w.Write([]byte(`{"error":"reconnect the DigitalOcean account to resize","code":"reconnect_required"}`)) //nolint:errcheck
		}
	})
	cs := session(t, fakeClients{url: url, token: "tok", org: "acme"}, Options{})
	res := call(t, cs, "goship_resize_cluster", map[string]any{"cluster": "vulcan", "size": "s-2vcpu-4gb"})
	if got := lastLine(text(res)); !res.IsError || got != "code: reconnect_required" {
		t.Errorf("isError=%v last line %q, want code: reconnect_required", res.IsError, got)
	}
}

const (
	serverCommand = "curl -fsSL https://goship.sh/install/k7q2 | sudo sh"
	serverInstall = `{"command":"` + serverCommand + `","url":"https://goship.sh/install/k7q2","expires_at":"2026-12-16T15:04:00Z","goship_address":"198.51.100.7",` +
		`"ports":[{"port":22,"from":"198.51.100.7","purpose":"SSH (or the port your server's SSH uses)"},{"port":6443,"from":"198.51.100.7","purpose":"Kubernetes API"},` +
		`{"port":20443,"from":"198.51.100.7","purpose":"builds"},{"port":20500,"from":"198.51.100.7","purpose":"image registry"},` +
		`{"port":80,"from":"anywhere","purpose":"apps"},{"port":443,"from":"anywhere","purpose":"apps"}]}`
	waitingCluster = `{"id":"c-prod","name":"prod-1","type":"vps","status":"pending","stage":"waiting_server","by_command":true,"can_new_command":true,"install":` + serverInstall + `}`

	handOver   = "Give install.command to the person to run on their server, with the ports in install.ports to open at the firewall, or run it yourself only over a shell you already have there. Never ask for a private key or a password."
	wantIPHint = "If the server's public address is not the one it reaches the internet from, give this command instead: " + serverCommand + " -s -- --ip <address>"
)

// serverAPI is an organization with one cluster, prod-1, that answers what
// the test gives for a read and records every call that changes something.
func serverAPI(t *testing.T, read string, record func(r *http.Request, body string)) string {
	t.Helper()
	return api(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodGet {
			record(r, string(b))
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/orgs/acme/clusters":
			w.Write([]byte(`[{"id":"c-prod","name":"prod-1","type":"vps","status":"pending","by_command":true}]`)) //nolint:errcheck
		case "GET /api/v1/orgs/acme/clusters/c-prod":
			w.Write([]byte(read)) //nolint:errcheck
		case "POST /api/v1/orgs/acme/clusters", "POST /api/v1/orgs/acme/clusters/c-prod/command":
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(waitingCluster)) //nolint:errcheck
		case "POST /api/v1/orgs/acme/clusters/c-prod/retry":
			w.Write([]byte(`{"id":"c-prod","name":"prod-1","type":"vps","status":"provisioning","stage":"installing_k3s","by_command":true}`)) //nolint:errcheck
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
}

// structured is a tool's result as plain JSON values.
func structured(t *testing.T, res *mcp.CallToolResult) map[string]any {
	t.Helper()
	raw, _ := json.Marshal(res.StructuredContent)
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("result %s: %v", raw, err)
	}
	return out
}

// checkInstallResult is the answer that hands over a command: the cluster
// as a read shows it, its install as the API answered it (the command, until
// when it works, the ports and the address they open to), and who runs it.
func checkInstallResult(t *testing.T, got map[string]any) {
	t.Helper()
	install, _ := got["install"].(map[string]any)
	ports, _ := install["ports"].([]any)
	if got["name"] != "prod-1" || got["stage"] != "waiting_server" ||
		install["command"] != serverCommand || install["expires_at"] != "2026-12-16T15:04:00Z" ||
		install["goship_address"] != "198.51.100.7" || len(ports) != 6 ||
		got["ip_hint"] != wantIPHint || got["next"] != handOver {
		raw, _ := json.Marshal(got)
		t.Fatalf("result %s", raw)
	}
	if first, _ := ports[0].(map[string]any); first["port"] != float64(22) || first["from"] != "198.51.100.7" {
		t.Errorf("first port %v", ports[0])
	}
	for _, key := range []string{"cluster", "command", "expires_at", "ports", "goship_address"} {
		if _, ok := got[key]; ok {
			t.Errorf("%s at the top level of %v", key, got)
		}
	}
}

// A cluster created on a cloud account is answered as before: the cluster
// itself, with nothing about a command.
func TestCreateClusterOnTheCloudAnswersTheClusterAsBefore(t *testing.T) {
	url := clustersAPI(t, func(*http.Request, string) {})
	cs := session(t, fakeClients{url: url, token: "tok", org: "acme"}, Options{})
	res := call(t, cs, "goship_create_cluster", map[string]any{"name": "edge", "cloud_account": "prod-do", "region": "nyc3", "size": "s-1vcpu-1gb"})
	if res.IsError {
		t.Fatal(text(res))
	}
	got := structured(t, res)
	if got["id"] != "c-new" || got["name"] != "edge" || got["status"] != "provisioning" {
		t.Errorf("result %v", got)
	}
	for _, key := range []string{"cluster", "next", "ip_hint", "install"} {
		if _, ok := got[key]; ok {
			t.Errorf("%s in a cloud create's result %v", key, got)
		}
	}
}

// What a client is told the cluster tools answer is the cluster's own fields
// at the top level, beside next and ip_hint.
func TestClusterToolsAdvertiseTheClusterAtTheTopLevel(t *testing.T) {
	all := toolsByName(t, Options{})
	for _, name := range []string{"goship_get_cluster", "goship_create_cluster", "goship_retry_cluster", "goship_new_cluster_command"} {
		tl := all[name]
		if tl == nil {
			t.Errorf("%s is not registered", name)
			continue
		}
		raw, _ := json.Marshal(tl.OutputSchema)
		var s struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(raw, &s); err != nil {
			t.Fatalf("%s output schema %s: %v", name, raw, err)
		}
		for _, key := range []string{"id", "name", "status", "stage", "failure_code", "install", "next", "ip_hint"} {
			if _, ok := s.Properties[key]; !ok {
				t.Errorf("%s output schema lacks %s: %s", name, key, raw)
			}
		}
		if _, ok := s.Properties["cluster"]; ok {
			t.Errorf("%s output schema nests the cluster: %s", name, raw)
		}
		var hint struct {
			Description string `json:"description"`
		}
		if err := json.Unmarshal(s.Properties["ip_hint"], &hint); err != nil || !strings.Contains(hint.Description, "give instead") {
			t.Errorf("%s output schema does not say what ip_hint is: %s", name, s.Properties["ip_hint"])
		}
	}
}

// A server the person already has is added with a command, not an address
// and a key: the answer hands the command over and says who may run it.
func TestCreateClusterWithServerAnswersTheCommandAndWhoRunsIt(t *testing.T) {
	var posted []string
	url := serverAPI(t, waitingCluster, func(r *http.Request, body string) {
		posted = append(posted, r.Method+" "+r.URL.Path+" "+body)
	})
	cs := session(t, fakeClients{url: url, token: "tok", org: "acme"}, Options{})

	res := call(t, cs, "goship_create_cluster", map[string]any{"name": "prod-1", "server": true, "environments": []string{"development"}})
	if res.IsError {
		t.Fatal(text(res))
	}
	want := `POST /api/v1/orgs/acme/clusters {"name":"prod-1","environments":["development"],"server":true}`
	if len(posted) != 1 || posted[0] != want {
		t.Errorf("posted %v, want %s", posted, want)
	}
	checkInstallResult(t, structured(t, res))

	// Whatever belongs to another way in is refused by name, before the API
	// is called.
	for arg, v := range map[string]any{
		"host": "203.0.113.10", "ssh_key": "KEY", "cloud_account": "prod-do", "region": "nyc3",
		"size": "s-1vcpu-1gb", "ssh_user": "root", "port": 2222,
	} {
		t.Run(arg, func(t *testing.T) {
			posted = nil
			res := call(t, cs, "goship_create_cluster", map[string]any{"name": "prod-1", "server": true, arg: v})
			msg := text(res)
			if !res.IsError || !strings.HasPrefix(msg, arg+" does not go with server: true") || strings.Count(strings.TrimSpace(strings.SplitN(msg, "\n", 2)[0]), ". ") > 0 || len(posted) != 0 {
				t.Errorf("isError=%v %q, posted %v", res.IsError, msg, posted)
			}
		})
	}
}

func TestRetryClusterTool(t *testing.T) {
	var calls []string
	url := serverAPI(t, waitingCluster, func(r *http.Request, body string) {
		calls = append(calls, r.Method+" "+r.URL.Path)
	})
	cs := session(t, fakeClients{url: url, token: "tok", org: "acme"}, Options{})
	res := call(t, cs, "goship_retry_cluster", map[string]any{"cluster": "prod-1"})
	if res.IsError {
		t.Fatal(text(res))
	}
	if len(calls) != 1 || calls[0] != "POST /api/v1/orgs/acme/clusters/c-prod/retry" {
		t.Errorf("calls %v", calls)
	}
	if got := structured(t, res); got["status"] != "provisioning" || got["stage"] != "installing_k3s" {
		t.Errorf("result %v", got)
	}

	// A retry the API refuses comes back with its sentence.
	const refusal = "This cluster cannot be tried again: remove it and add the server again."
	url = api(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Write([]byte(`[{"id":"c-prod","name":"prod-1"}]`)) //nolint:errcheck
			return
		}
		w.WriteHeader(http.StatusConflict)
		w.Write([]byte(`{"error":"` + refusal + `"}`)) //nolint:errcheck
	})
	cs = session(t, fakeClients{url: url, token: "tok", org: "acme"}, Options{})
	if res := call(t, cs, "goship_retry_cluster", map[string]any{"cluster": "prod-1"}); !res.IsError || !strings.Contains(text(res), refusal) {
		t.Errorf("isError=%v %q", res.IsError, text(res))
	}
}

func TestNewClusterCommandTool(t *testing.T) {
	var calls []string
	url := serverAPI(t, waitingCluster, func(r *http.Request, body string) {
		calls = append(calls, r.Method+" "+r.URL.Path)
	})
	cs := session(t, fakeClients{url: url, token: "tok", org: "acme"}, Options{})
	res := call(t, cs, "goship_new_cluster_command", map[string]any{"cluster": "prod-1"})
	if res.IsError {
		t.Fatal(text(res))
	}
	if len(calls) != 1 || calls[0] != "POST /api/v1/orgs/acme/clusters/c-prod/command" {
		t.Errorf("calls %v", calls)
	}
	checkInstallResult(t, structured(t, res))
}

// A cluster read says why it failed, what the server reported and what may
// be done about it, and for a cluster that waits what comes next.
func TestGetClusterCarriesTheFailure(t *testing.T) {
	const details = "FAIL port 6443 is in use\nFAIL 1 GB of memory, 2 GB needed"
	failed := `{"id":"c-prod","name":"prod-1","status":"error","stage":"installing_k3s","failure_code":"install_failed",` +
		`"error_message":"Kubernetes did not start: run goship cluster retry.","failure_details":"` + strings.ReplaceAll(details, "\n", `\n`) + `",` +
		`"can_retry":true,"server":{"vcpu":2,"memory_mib":4096,"disk_gib":80,"disk_free_gib":70,"system":"Ubuntu 24.04","arch":"amd64"}}`
	checksFailed := `{"id":"c-prod","name":"prod-1","status":"pending","stage":"waiting_server","failure_code":"port_in_use",` +
		`"error_message":"Port 6443 is in use on the server.","can_new_command":true,"install":` + serverInstall + `}`
	expired := `{"id":"c-prod","name":"prod-1","status":"pending","stage":"waiting_server","by_command":true,"can_new_command":true}`
	checksFailedExpired := `{"id":"c-prod","name":"prod-1","status":"pending","stage":"waiting_server","failure_code":"port_in_use",` +
		`"error_message":"Port 6443 is in use on the server.","can_new_command":true}`
	checksFailedReadOnly := `{"id":"c-prod","name":"prod-1","status":"pending","stage":"waiting_server","failure_code":"port_in_use",` +
		`"error_message":"Port 6443 is in use on the server."}`
	activeNewCommand := `{"id":"c-prod","name":"prod-1","status":"active","stage":"measuring","install":` + serverInstall + `}`
	const checks = "The server did not pass its checks: fix what the sentence names and run the same command again."
	const expiredNext = "The command expired: call goship_new_cluster_command."

	for _, c := range []struct {
		name, read string
		check      func(t *testing.T, got map[string]any)
	}{
		{"failed", failed, func(t *testing.T, got map[string]any) {
			server, _ := got["server"].(map[string]any)
			if got["failure_code"] != "install_failed" || got["failure_details"] != details || got["can_retry"] != true ||
				server["system"] != "Ubuntu 24.04" || server["vcpu"] != float64(2) {
				t.Errorf("result %v", got)
			}
			if _, ok := got["install"]; ok {
				t.Errorf("install without one from the API: %v", got)
			}
			if _, ok := got["next"]; ok {
				t.Errorf("next for a cluster that does not wait: %v", got)
			}
		}},
		{"waiting with a command", waitingCluster, func(t *testing.T, got map[string]any) {
			install, _ := got["install"].(map[string]any)
			if install["command"] != serverCommand || got["can_new_command"] != true || got["next"] != handOver {
				t.Errorf("result %v", got)
			}
		}},
		{"waiting after failed checks", checksFailed, func(t *testing.T, got map[string]any) {
			if got["failure_code"] != "port_in_use" || got["install"] == nil || got["next"] != checks {
				t.Errorf("result %v", got)
			}
		}},
		{"waiting with the command expired", expired, func(t *testing.T, got map[string]any) {
			if _, ok := got["install"]; ok || got["next"] != expiredNext {
				t.Errorf("result %v", got)
			}
		}},
		// A dead command is never to be run again: the way on is a new one.
		{"failed checks with the command expired", checksFailedExpired, func(t *testing.T, got map[string]any) {
			if _, ok := got["install"]; ok || got["next"] != expiredNext {
				t.Errorf("result %v", got)
			}
		}},
		// A caller who may not manage clusters sees no command, and still learns
		// what the person has to do on the server.
		{"failed checks, read by someone who cannot manage clusters", checksFailedReadOnly, func(t *testing.T, got map[string]any) {
			if got["next"] != checks {
				t.Errorf("result %v", got)
			}
		}},
		{"active with a new command", activeNewCommand, func(t *testing.T, got map[string]any) {
			if got["next"] != handOver || got["ip_hint"] != wantIPHint {
				t.Errorf("result %v", got)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			url := serverAPI(t, c.read, func(*http.Request, string) {})
			cs := session(t, fakeClients{url: url, token: "tok", org: "acme"}, Options{})
			res := call(t, cs, "goship_get_cluster", map[string]any{"cluster": "prod-1"})
			if res.IsError {
				t.Fatal(text(res))
			}
			c.check(t, structured(t, res))
		})
	}
}

// ip_hint is the whole command to give instead, and only for a command piped
// to sudo sh: another wording would turn the hint into a broken command.
func TestIPHintOnlyForACommandPipedToSudoSh(t *testing.T) {
	const other = "curl -fsSL https://goship.sh/install/k7q2 -o /tmp/i && sudo sh /tmp/i"
	for _, tc := range []struct{ name, read, want string }{
		{"piped", waitingCluster, wantIPHint},
		{"another shape", strings.Replace(waitingCluster, serverCommand, other, 1), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			url := serverAPI(t, tc.read, func(*http.Request, string) {})
			cs := session(t, fakeClients{url: url, token: "tok", org: "acme"}, Options{})
			res := call(t, cs, "goship_get_cluster", map[string]any{"cluster": "prod-1"})
			if res.IsError {
				t.Fatal(text(res))
			}
			got := structured(t, res)
			hint, present := got["ip_hint"]
			if tc.want == "" && present || tc.want != "" && hint != tc.want {
				t.Errorf("ip_hint = %v (present %v), want %q", hint, present, tc.want)
			}
			if install, _ := got["install"].(map[string]any); install == nil {
				t.Errorf("no install: %v", got)
			}
		})
	}
}

// The installation refuses a host that is not an IP address once it issues
// the build service's certificate.
func TestCreateClusterHostIsAnIPv4Address(t *testing.T) {
	desc := properties(t, toolsByName(t, Options{})["goship_create_cluster"])["host"]
	if !strings.Contains(desc, "its public IPv4 address") || strings.Contains(desc, "hostname") {
		t.Errorf("host: %q", desc)
	}
}
