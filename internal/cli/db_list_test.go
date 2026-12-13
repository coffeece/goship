package cli

import (
	"net/http"
	"strings"
	"testing"
)

const dbWithCredentials = `{"name":"orders","plan":"db-small","db_name":"svc_orders","db_user":"u_orders","db_password":"s3cr3t-p4ssw0rd","status":"active","placement":"goship"}`

func stubDatabases(t *testing.T) {
	t.Helper()
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/orgs/acme/projects/atlas/environments/production/databases":
			w.Write([]byte("[" + dbWithCredentials + "]")) //nolint:errcheck
		case "/api/v1/orgs/acme/projects/atlas/environments/production/databases/orders":
			w.Write([]byte(dbWithCredentials)) //nolint:errcheck
		case "/api/v1/orgs/acme/projects/atlas/environments/production/databases/orders/stats":
			w.Write([]byte(`{"size_mb":"12","connections":3,"max_size_mb":500,"max_connections":20}`)) //nolint:errcheck
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
}

// `goship dbs` never prints a database's credentials, as a table or as
// JSON, whatever the API sends.
func TestDBsNeverPrintsCredentials(t *testing.T) {
	stubDatabases(t)
	for _, args := range [][]string{{"dbs"}, {"dbs", "--output", "json"}} {
		out, errOut, err := runBoth(t, args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if !strings.Contains(out, "svc_orders") {
			t.Errorf("%v lacks the database:\n%s", args, out)
		}
		for _, s := range []string{"s3cr3t-p4ssw0rd", "u_orders", "db_password", "db_user"} {
			if strings.Contains(out+errOut, s) {
				t.Errorf("%v prints %q:\n%s%s", args, s, out, errOut)
			}
		}
	}
}

// `goship db info` shows one database: its columns as a table, and its
// connection details in JSON.
func TestDBInfoShowsOneDatabase(t *testing.T) {
	stubDatabases(t)
	out, err := run(t, "", "db", "info", "orders")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"NAME", "DATABASE", "orders", "svc_orders", "db-small", "active", "SIZE (MB)", "12"} {
		if !strings.Contains(out, want) {
			t.Errorf("the table lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "s3cr3t-p4ssw0rd") {
		t.Errorf("the table prints the password:\n%s", out)
	}

	out, err = run(t, "", "db", "info", "orders", "--output", "json")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"db_user": "u_orders"`, `"db_password": "s3cr3t-p4ssw0rd"`, `"db_name": "svc_orders"`} {
		if !strings.Contains(out, want) {
			t.Errorf("the JSON lacks %s:\n%s", want, out)
		}
	}
}
