package render

import (
	"encoding/json"
	"strings"
	"testing"
)

type app struct {
	Name    string   `json:"name" table:"NAME"`
	Status  string   `json:"status" table:"STATUS"`
	Domains []string `json:"domains" table:"DOMAINS"`
	OrgID   string   `json:"org_id"`
}

func render(t *testing.T, format string, v any) string {
	t.Helper()
	var out strings.Builder
	if err := New(&out, format).Render(v); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestTableUsesTaggedFieldsInOrder(t *testing.T) {
	got := render(t, Table, []app{
		{Name: "api", Status: "running", Domains: []string{"api.example"}, OrgID: "hidden"},
		{Name: "worker", Status: "stopped"},
	})

	if !strings.HasPrefix(got, "NAME") || !strings.Contains(got, "DOMAINS") {
		t.Errorf("missing headers:\n%s", got)
	}
	if strings.Contains(got, "hidden") || strings.Contains(got, "ORG_ID") {
		t.Errorf("untagged fields must stay out of the table:\n%s", got)
	}
	if !strings.Contains(got, "worker") {
		t.Errorf("missing row:\n%s", got)
	}
}

func TestTableRendersEmptyValuesAsADash(t *testing.T) {
	got := render(t, Table, []app{{Name: "worker"}})
	if strings.Count(got, "-") < 2 {
		t.Errorf("empty status and domains should both render as -:\n%s", got)
	}
}

func TestEmptySliceSaysSo(t *testing.T) {
	if got := render(t, Table, []app{}); !strings.Contains(got, "No results") {
		t.Errorf("got %q", got)
	}
}

// JSON is the agent-facing contract: it carries the full API shape, not the
// curated subset the table shows.
func TestJSONKeepsUntaggedFields(t *testing.T) {
	got := render(t, JSON, []app{{Name: "api", OrgID: "org-1"}})

	var back []map[string]any
	if err := json.Unmarshal([]byte(got), &back); err != nil {
		t.Fatal(err)
	}
	if back[0]["org_id"] != "org-1" {
		t.Errorf("org_id missing from JSON output: %s", got)
	}
}

func TestMessageIsStructuredInJSONMode(t *testing.T) {
	var out strings.Builder
	if err := New(&out, JSON).Message("app %s created", "api"); err != nil {
		t.Fatal(err)
	}

	var back map[string]string
	if err := json.Unmarshal([]byte(out.String()), &back); err != nil {
		t.Fatalf("message must stay parseable in json mode: %v", err)
	}
	if back["message"] != "app api created" {
		t.Errorf("got %q", back["message"])
	}
}

// The extra data joins the message in JSON; a table prints the line alone.
func TestMessageWithAddsFieldsInJSONOnly(t *testing.T) {
	extra := map[string]any{"billing_starts_at": "2099-01-02T12:00:00Z"}

	var out strings.Builder
	if err := New(&out, JSON).MessageWith(extra, "app %s created", "api"); err != nil {
		t.Fatal(err)
	}
	if want := `{"billing_starts_at":"2099-01-02T12:00:00Z","message":"app api created"}` + "\n"; out.String() != want {
		t.Errorf("json = %q, want %q", out.String(), want)
	}

	out.Reset()
	if err := New(&out, Table).MessageWith(extra, "app %s created", "api"); err != nil {
		t.Fatal(err)
	}
	if out.String() != "app api created\n" {
		t.Errorf("table = %q", out.String())
	}
}

func TestSingleStructRendersAsOneRow(t *testing.T) {
	got := render(t, Table, app{Name: "api", Status: "running"})
	if lines := strings.Count(strings.TrimSpace(got), "\n"); lines != 1 {
		t.Errorf("want header + one row, got:\n%s", got)
	}
}

type appDetail struct {
	app
	Secret string `json:"secret"`
	Region string `json:"region" table:"REGION"`
}

// A struct that embeds another shows the embedded one's columns first, then
// its own.
func TestTableShowsTheColumnsOfAnEmbeddedStruct(t *testing.T) {
	got := render(t, Table, appDetail{app: app{Name: "api", Status: "running"}, Secret: "hidden", Region: "gru"})
	lines := strings.Split(strings.TrimSpace(got), "\n")
	if len(lines) != 2 || strings.Join(strings.Fields(lines[0]), " ") != "NAME STATUS DOMAINS REGION" ||
		strings.Join(strings.Fields(lines[1]), " ") != "api running - gru" {
		t.Errorf("table = %q", got)
	}
}
