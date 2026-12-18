package portal

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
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
