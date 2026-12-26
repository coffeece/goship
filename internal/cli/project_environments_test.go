package cli

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

const projectEnvironmentsJSON = `[` +
	`{"environment":{"slug":"staging","name":"Staging"},"cluster":{"id":"c1","name":"homolog"},"pinned":true,"apps":2,"databases":1,"volumes":0,"apps_domain":"c74jdpqbfb.apps.goship.sh"},` +
	`{"environment":{"slug":"production","name":"Production"},"cluster":{"id":"","name":""},"pinned":false,"apps":0,"databases":0,"volumes":0}]`

// `project environments` says, per environment, where the project runs and
// where its apps answer once it has a domain of its own there.
func TestProjectEnvironments(t *testing.T) {
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/orgs/acme/projects/atlas/environments" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		w.Write([]byte(projectEnvironmentsJSON)) //nolint:errcheck
	})
	out, err := run(t, "", "project", "environments")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 {
		t.Fatalf("output:\n%s", out)
	}
	if got := strings.Join(strings.Fields(lines[0]), " "); got != "ENVIRONMENT CLUSTER PINNED APPS DATABASES VOLUMES APPS ANSWER AT" {
		t.Errorf("header = %q", got)
	}
	if got := strings.Join(strings.Fields(lines[1]), " "); got != "staging homolog yes 2 1 0 <app>.c74jdpqbfb.apps.goship.sh" {
		t.Errorf("row = %q", got)
	}
	if got := strings.Join(strings.Fields(lines[2]), " "); got != "production - no 0 0 0 -" {
		t.Errorf("row with no cluster = %q", got)
	}
}

// -o json is the list as the API answered it.
func TestProjectEnvironmentsJSON(t *testing.T) {
	stubAPIWithOrg(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(projectEnvironmentsJSON)) //nolint:errcheck
	})
	out, err := run(t, "", "project", "environments", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	var got []struct {
		Environment struct {
			Slug string `json:"slug"`
		} `json:"environment"`
		AppsDomain string `json:"apps_domain"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || len(got) != 2 || got[0].Environment.Slug != "staging" ||
		got[0].AppsDomain != "c74jdpqbfb.apps.goship.sh" || got[1].AppsDomain != "" {
		t.Errorf("stdout is not the list: %v\n%s", err, out)
	}
}
