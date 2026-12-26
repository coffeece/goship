package mcptools

import (
	"net/http"
	"strings"
	"testing"
)

// The tool answers the project's environments as the API sent them,
// apps_domain included where the project has one.
func TestListProjectEnvironments(t *testing.T) {
	url := api(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/orgs/acme/projects/atlas/environments" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		w.Write([]byte(`[{"environment":{"slug":"staging","name":"Staging"},"cluster":{"id":"c1","name":"homolog"},"pinned":false,"apps":1,"databases":0,"volumes":0,"apps_domain":"c74jdpqbfb.apps.goship.sh"},` + //nolint:errcheck
			`{"environment":{"slug":"production","name":"Production"},"cluster":{"id":"","name":""},"pinned":false,"apps":0,"databases":0,"volumes":0}]`))
	})
	cs := session(t, fakeClients{url: url, token: "tok", org: "acme", project: "atlas"}, Options{})
	res := call(t, cs, "goship_list_project_environments", nil)
	got := text(res)
	if res.IsError || !strings.Contains(got, `"apps_domain":"c74jdpqbfb.apps.goship.sh"`) || strings.Count(got, "apps_domain") != 1 {
		t.Errorf("isError=%v %s", res.IsError, got)
	}

	all := toolsByName(t, Options{})
	tl, ok := all["goship_list_project_environments"]
	if !ok || !tl.Annotations.ReadOnlyHint {
		t.Fatalf("goship_list_project_environments must be registered read-only: %+v", tl)
	}
	props := properties(t, tl)
	if _, ok := props["project"]; !ok {
		t.Error("it takes a project")
	}
	if _, ok := props["environment"]; ok {
		t.Error("it lists every environment, so it takes none")
	}
}
