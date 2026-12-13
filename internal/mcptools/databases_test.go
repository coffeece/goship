package mcptools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

const dbWithCredentials = `{"name":"orders","db_name":"svc_orders","db_user":"u_orders","db_password":"s3cr3t-p4ssw0rd","status":"active"}`

func databasesAPI(t *testing.T) string {
	t.Helper()
	return api(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/databases"):
			w.Write([]byte("[" + dbWithCredentials + "]")) //nolint:errcheck
		case strings.HasSuffix(r.URL.Path, "/databases/orders"):
			w.Write([]byte(dbWithCredentials)) //nolint:errcheck
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
}

// Listing databases never puts a password in front of the agent, whatever
// the API sends, and the tool does not describe one either.
func TestListDatabasesCarriesNoCredentials(t *testing.T) {
	cs := session(t, fakeClients{url: databasesAPI(t), token: "tok", org: "acme", project: "atlas"}, Options{})
	res := call(t, cs, "goship_list_databases", map[string]any{})
	if res.IsError {
		t.Fatal(text(res))
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "svc_orders") {
		t.Fatalf("the listing lacks the database: %s", raw)
	}
	for _, s := range []string{"s3cr3t-p4ssw0rd", "u_orders", "db_password", "db_user"} {
		if strings.Contains(string(raw), s) {
			t.Errorf("the listing carries %q: %s", s, raw)
		}
	}

	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range tools.Tools {
		if tl.Name != "goship_list_databases" {
			continue
		}
		def, err := json.Marshal(tl)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(def), "password") {
			t.Errorf("goship_list_databases describes a password: %s", def)
		}
	}
}

// One database, asked for by name, still comes with its connection details.
func TestGetDatabaseCarriesItsConnectionDetails(t *testing.T) {
	cs := session(t, fakeClients{url: databasesAPI(t), token: "tok", org: "acme", project: "atlas"}, Options{})
	res := call(t, cs, "goship_get_database", map[string]any{"database": "orders"})
	if res.IsError {
		t.Fatal(text(res))
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"svc_orders", "u_orders", "s3cr3t-p4ssw0rd"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("the database lacks %q: %s", want, raw)
		}
	}
}
