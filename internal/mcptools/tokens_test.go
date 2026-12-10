package mcptools

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Deploy tokens belong to the organization: the tools call its routes, pass
// the scope as given and return the secret once.
func TestDeployTokenToolsCallTheAPI(t *testing.T) {
	var calls []string
	var created map[string]any
	url := api(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		switch r.Method {
		case http.MethodPost:
			created = nil
			json.NewDecoder(r.Body).Decode(&created) //nolint:errcheck
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"id":"t2","name":"ci","project":"web","environment":"production","prefix":"gsp_ab","token":"gsp_secret"}`)) //nolint:errcheck
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			w.Write([]byte(`[{"id":"t1","name":"old","project":"web","prefix":"gsp_cd"}]`)) //nolint:errcheck
		}
	})
	cs := session(t, fakeClients{url: url, token: "tok", org: "acme", project: "atlas"}, Options{})

	res := call(t, cs, "goship_list_deploy_tokens", map[string]any{"project": "web"})
	var list DeployTokenList
	raw, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(raw, &list); res.IsError || err != nil || len(list.Tokens) != 1 || list.Tokens[0].Project != "web" {
		t.Fatalf("list: %s %v %q", raw, err, text(res))
	}

	res = call(t, cs, "goship_create_deploy_token", map[string]any{"name": "ci", "project": "web", "environment": "production", "expires_in_days": 30})
	if res.IsError || !strings.Contains(text(res), "gsp_secret") {
		t.Errorf("create: %q", text(res))
	}
	if created["project"] != "web" || created["environment"] != "production" || created["expires_in_days"] != float64(30) {
		t.Errorf("create body = %v", created)
	}

	// The selected project never confines a token on its own.
	res = call(t, cs, "goship_create_deploy_token", map[string]any{"name": "wide"})
	if _, ok := created["project"]; res.IsError || ok {
		t.Errorf("an unscoped create sent a project: %v %q", created, text(res))
	}

	if res = call(t, cs, "goship_revoke_deploy_token", map[string]any{"id": "t1", "org": "other"}); res.IsError {
		t.Errorf("revoke: %q", text(res))
	}
	want := "GET /api/v1/orgs/acme/tokens?project=web|POST /api/v1/orgs/acme/tokens|POST /api/v1/orgs/acme/tokens|DELETE /api/v1/orgs/other/tokens/t1"
	if got := strings.Join(calls, "|"); got != want {
		t.Errorf("calls = %s", got)
	}
}
