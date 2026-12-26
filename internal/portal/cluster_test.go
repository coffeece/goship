package portal

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRetryClusterPostsToRetry(t *testing.T) {
	var gotMethod, gotPath string
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		w.Write([]byte(`{"id":"c1","name":"prod-1","status":"provisioning","stage":"installing_k3s"}`)) //nolint:errcheck
	})

	cl, err := c.RetryCluster(context.Background(), "acme", "c1")
	if err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodPost || gotPath != "/api/v1/orgs/acme/clusters/c1/retry" {
		t.Errorf("request = %s %s", gotMethod, gotPath)
	}
	if cl.Status != "provisioning" || cl.Stage != "installing_k3s" {
		t.Errorf("cluster = %+v", cl)
	}
}

func TestNewClusterCommandPostsToCommand(t *testing.T) {
	var gotMethod, gotPath string
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		w.Write([]byte(`{"id":"c1","name":"prod-1","status":"pending","stage":"waiting_server","install":{"command":"curl -fsSL https://goship.sh/install/abc | sudo sh"}}`)) //nolint:errcheck
	})

	cl, err := c.NewClusterCommand(context.Background(), "acme", "c 1")
	if err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodPost || gotPath != "/api/v1/orgs/acme/clusters/c 1/command" {
		t.Errorf("request = %s %s", gotMethod, gotPath)
	}
	if cl.Install == nil || cl.Install.Command != "curl -fsSL https://goship.sh/install/abc | sudo sh" {
		t.Errorf("cluster = %+v", cl)
	}
}

// The wire names of what a cluster added by command carries: a renamed tag
// decodes to a zero value and nothing fails.
func TestClusterDecodesItsFailureServerAndInstall(t *testing.T) {
	var cl Cluster
	err := json.Unmarshal([]byte(`{"id":"c1","name":"prod-1","status":"error","stage":"installing_k3s",
		"error_message":"The installation failed. Try again.","failure_code":"install_failed","failure_details":"line 1\nline 2",
		"by_command":true,"can_retry":true,"can_new_command":true,
		"server":{"vcpu":4,"memory_mib":8192,"disk_gib":160,"disk_free_gib":120,"system":"Ubuntu 24.04","arch":"amd64"},
		"install":{"command":"curl -fsSL https://goship.sh/install/abc | sudo sh","url":"https://goship.sh/install/abc",
			"expires_at":"2026-12-17T15:04:00Z","goship_address":"198.51.100.7",
			"ports":[{"port":22,"from":"198.51.100.7","purpose":"SSH"},{"port":80,"from":"anywhere","purpose":"apps"}]}}`), &cl)
	if err != nil {
		t.Fatal(err)
	}
	if cl.FailureCode != "install_failed" || cl.FailureDetails != "line 1\nline 2" || !cl.ByCommand || !cl.CanRetry || !cl.CanNewCommand {
		t.Errorf("cluster = %+v", cl)
	}
	wantServer := &ClusterServer{VCPU: 4, MemoryMiB: 8192, DiskGiB: 160, DiskFreeGiB: 120, System: "Ubuntu 24.04", Arch: "amd64"}
	if !reflect.DeepEqual(cl.Server, wantServer) {
		t.Errorf("server = %+v, want %+v", cl.Server, wantServer)
	}
	wantInstall := &ClusterInstall{
		Command:       "curl -fsSL https://goship.sh/install/abc | sudo sh",
		URL:           "https://goship.sh/install/abc",
		ExpiresAt:     time.Date(2026, 12, 17, 15, 4, 0, 0, time.UTC),
		GoShipAddress: "198.51.100.7",
		Ports:         []InstallPort{{Port: 22, From: "198.51.100.7", Purpose: "SSH"}, {Port: 80, From: "anywhere", Purpose: "apps"}},
	}
	if !reflect.DeepEqual(cl.Install, wantInstall) {
		t.Errorf("install = %+v, want %+v", cl.Install, wantInstall)
	}
}

// Through a pipe, sh takes the script's own arguments after -s --; any other
// wording of the command has no line with --ip.
func TestCommandWithIP(t *testing.T) {
	for _, tc := range []struct{ command, want string }{
		{"curl -fsSL https://goship.sh/install/abc | sudo sh", "curl -fsSL https://goship.sh/install/abc | sudo sh -s -- --ip <address>"},
		{"curl -fsSL https://goship.sh/install/abc | sudo sh  ", "curl -fsSL https://goship.sh/install/abc | sudo sh -s -- --ip <address>"},
		{"curl -fsSL https://goship.sh/install/abc -o /tmp/i && sudo sh /tmp/i", ""},
		{"", ""},
	} {
		got, ok := ClusterInstall{Command: tc.command}.CommandWithIP()
		if got != tc.want || ok != (tc.want != "") {
			t.Errorf("%q: got %q, %v; want %q", tc.command, got, ok, tc.want)
		}
	}
}

// A Kubernetes cluster the cloud provider runs is asked for with kind, and
// the node counts go out only when given.
func TestCreateClusterSendsKubernetes(t *testing.T) {
	var body map[string]any
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		body = nil
		json.NewDecoder(r.Body).Decode(&body) //nolint:errcheck
		w.WriteHeader(http.StatusAccepted)
		w.Write([]byte(`{"id":"c1","name":"prod","type":"managed","status":"creating","stage":"creating_cluster","node_count":2,"node_min":2,"node_max":4}`)) //nolint:errcheck
	})

	cl, err := c.CreateCluster(context.Background(), "acme", CreateClusterRequest{
		Name: "prod", Kind: "kubernetes", CloudAccountID: "acc-1", Region: "southamerica-east1-a", Size: "e2-standard-2",
		Nodes: 2, MaxNodes: 4, Environments: []string{"production"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"name": "prod", "kind": "kubernetes", "cloud_account_id": "acc-1", "region": "southamerica-east1-a", "size": "e2-standard-2",
		"nodes": float64(2), "max_nodes": float64(4), "environments": []any{"production"},
	}
	if !reflect.DeepEqual(body, want) {
		t.Errorf("body = %v\nwant %v", body, want)
	}
	if cl.Type != "managed" || cl.NodeCount != 2 || cl.NodeMin != 2 || cl.NodeMax != 4 {
		t.Errorf("cluster = %+v", cl)
	}

	// A fixed pool leaves max_nodes out.
	if _, err := c.CreateCluster(context.Background(), "acme", CreateClusterRequest{Name: "prod", Kind: "kubernetes", Nodes: 2}); err != nil {
		t.Fatal(err)
	}
	if _, ok := body["max_nodes"]; ok || body["nodes"] != float64(2) {
		t.Errorf("body = %v", body)
	}
}

// A scale sends only the fields given; max_nodes 0 (a fixed pool) is one of
// them.
func TestScaleClusterSendsOnlyWhatWasGiven(t *testing.T) {
	var raw string
	var gotMethod, gotPath string
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		b, _ := io.ReadAll(r.Body)
		raw = strings.TrimSpace(string(b))
		w.WriteHeader(http.StatusAccepted)
		w.Write([]byte(`{"id":"c1","name":"prod","type":"managed","status":"resizing","stage":"changing_nodes"}`)) //nolint:errcheck
	})
	three, zero := 3, 0
	for _, tc := range []struct {
		req  ScaleClusterRequest
		want string
	}{
		{ScaleClusterRequest{Nodes: &three}, `{"nodes":3}`},
		{ScaleClusterRequest{MaxNodes: &zero}, `{"max_nodes":0}`},
		{ScaleClusterRequest{Size: "e2-standard-4"}, `{"size":"e2-standard-4"}`},
		{ScaleClusterRequest{Nodes: &three, MaxNodes: &zero, Size: "e2-standard-4"}, `{"nodes":3,"max_nodes":0,"size":"e2-standard-4"}`},
	} {
		cl, err := c.ScaleCluster(context.Background(), "acme", "c1", tc.req)
		if err != nil {
			t.Fatal(err)
		}
		if gotMethod != http.MethodPost || gotPath != "/api/v1/orgs/acme/clusters/c1/scale" {
			t.Errorf("request = %s %s", gotMethod, gotPath)
		}
		if raw != tc.want {
			t.Errorf("body = %s, want %s", raw, tc.want)
		}
		if cl.Status != "resizing" || cl.Stage != "changing_nodes" {
			t.Errorf("cluster = %+v", cl)
		}
	}
}

func TestKubernetesOptionsDecodesBothAnswers(t *testing.T) {
	answer := `{"ready":true,"regions":[{"slug":"southamerica-east1-a","label":"São Paulo (a)","country":"BR"}],` +
		`"sizes":[{"slug":"e2-standard-2","label":"e2-standard-2","vcpu":2,"memory_mb":8192,"disk_gb":100,"price_monthly":48.9,"currency":"USD"}],` +
		`"version":"1.36.4-gke.200","costs":[{"label":"Cluster management fee","monthly":73,"currency":"USD","note":"one zonal cluster is free","url":"https://cloud.google.com/kubernetes-engine/pricing"}]}`
	var gotQuery string
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		w.Write([]byte(answer)) //nolint:errcheck
	})
	o, err := c.KubernetesOptions(context.Background(), "acme", "acc-1", "southamerica-east1-a")
	if err != nil {
		t.Fatal(err)
	}
	if gotQuery != "region=southamerica-east1-a" {
		t.Errorf("query = %q", gotQuery)
	}
	if !o.Ready || o.Version != "1.36.4-gke.200" || len(o.Regions) != 1 || o.Regions[0].Slug != "southamerica-east1-a" ||
		len(o.Sizes) != 1 || o.Sizes[0].Label != "e2-standard-2" || o.Sizes[0].VCPU != 2 ||
		len(o.Costs) != 1 || o.Costs[0].Monthly == nil || *o.Costs[0].Monthly != 73 || o.Costs[0].URL == "" {
		t.Errorf("options = %+v", o)
	}

	answer = `{"ready":false,"update":{"method":"gcp_command","project_id":"acme-prod","can_reconnect":true},"message":"Update the connection."}`
	o, err = c.KubernetesOptions(context.Background(), "acme", "acc-1", "southamerica-east1-a")
	if err != nil {
		t.Fatal(err)
	}
	want := &AccountUpdate{Method: "gcp_command", ProjectID: "acme-prod", CanReconnect: true}
	if o.Ready || !reflect.DeepEqual(o.Update, want) || o.Message != "Update the connection." {
		t.Errorf("options = %+v, update %+v", o, o.Update)
	}
}

// The wire names of a managed cluster's own fields.
func TestClusterDecodesAManagedCluster(t *testing.T) {
	var cl Cluster
	err := json.Unmarshal([]byte(`{"id":"c1","name":"prod","type":"managed","status":"active","cloud_provider":"gcp",
		"cloud_region":"southamerica-east1-a","cloud_size":"e2-standard-2","node_count":2,"node_min":2,"node_max":4,"nodes_ready":2,
		"kubernetes_version":"1.36.4-gke.200","can_scale":true,"cloud_cluster_id":"goship-prod","health_code":"unreachable",
		"api_endpoint":"203.0.113.9"}`), &cl)
	if err != nil {
		t.Fatal(err)
	}
	if cl.NodeCount != 2 || cl.NodeMin != 2 || cl.NodeMax != 4 || cl.NodesReady != 2 || cl.KubernetesVersion != "1.36.4-gke.200" ||
		!cl.CanScale || cl.CloudClusterID != "goship-prod" || cl.HealthCode != "unreachable" || cl.APIEndpoint != "203.0.113.9" {
		t.Errorf("cluster = %+v", cl)
	}
}

func TestClusterBandsDecodesTheCatalogue(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`[{"slug":"node-4vcpu","display_name":"Small","max_vcpu":4,"price_cents":9900,"currency":"BRL"}]`)) //nolint:errcheck
	})
	bands, err := c.ClusterBands(context.Background())
	if err != nil || len(bands) != 1 || bands[0] != (ClusterBand{Slug: "node-4vcpu", DisplayName: "Small", MaxVCPU: 4, PriceCents: 9900, Currency: "BRL"}) {
		t.Errorf("bands = %+v, %v", bands, err)
	}
}
