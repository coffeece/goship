package portal

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// A listing has no place for a database's credentials, whatever the API
// sends; the read of one database carries them.
func TestADatabaseListingCarriesNoCredentials(t *testing.T) {
	const one = `{"name":"orders","db_name":"svc_orders","db_user":"u_orders","db_password":"s3cr3t-p4ssw0rd","status":"active"}`
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/databases") {
			w.Write([]byte("[" + one + "]")) //nolint:errcheck
			return
		}
		w.Write([]byte(one)) //nolint:errcheck
	})

	dbs, err := c.Databases(context.Background(), "acme", "atlas", "staging")
	if err != nil || len(dbs) != 1 || dbs[0].Name != "orders" || dbs[0].DBName != "svc_orders" {
		t.Fatalf("databases = %+v, err = %v", dbs, err)
	}
	raw, err := json.Marshal(dbs)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"s3cr3t-p4ssw0rd", "u_orders", "db_password", "db_user"} {
		if strings.Contains(string(raw), s) {
			t.Errorf("the listing carries %q: %s", s, raw)
		}
	}

	db, err := c.Database(context.Background(), "acme", "atlas", "staging", "orders")
	if err != nil || db.Name != "orders" || db.DBUser != "u_orders" || db.DBPassword != "s3cr3t-p4ssw0rd" {
		t.Errorf("database = %+v, err = %v, want its credentials", db, err)
	}
}
