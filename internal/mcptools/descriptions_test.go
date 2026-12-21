package mcptools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// An organization may have no shared cluster: no tool tells an agent that
// GoShip's shared cluster is where things go by default.
func TestNoToolPromisesTheSharedClusterAsADefault(t *testing.T) {
	tools, err := session(t, fakeClients{}, Options{Deploy: true}).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	descriptions := map[string]string{
		"goship_list_clusters":      "and, where the organization has it, GoShip's shared cluster (shared=true).",
		"goship_create_environment": "It starts on the organization's starting cluster (GoShip's shared one where the organization has it, else none until a cluster is added) and GoShip's PostgreSQL unless cluster and db_server name the organization's own.",
		"goship_create_cluster":     "omitted, every environment with no working cluster is pointed at it",
		"goship_delete_cluster":     "Disconnect a cluster; refused while apps, databases or volumes still use it. The environments that pointed at it go back to the organization's starting cluster. With destroy_server ",
		"goship_list_plans":         "App plans of an environment with no cluster answer no_cluster: a cluster must be added first.",
	}
	schemas := map[[2]string]string{
		{"goship_create_cluster", "environments"}: "omitted: every environment with no working cluster",
		{"goship_create_environment", "cluster"}:  "default: the organization's starting cluster, which may be none",
	}
	seen := map[string]bool{}
	for _, tl := range tools.Tools {
		if strings.Contains(tl.Description, "default: GoShip's shared cluster") || strings.Contains(string(schema(t, tl)), "default: GoShip's shared cluster") {
			t.Errorf("%s still promises the shared cluster as a default", tl.Name)
		}
		if want, ok := descriptions[tl.Name]; ok {
			seen[tl.Name] = true
			if !strings.Contains(tl.Description, want) {
				t.Errorf("%s description = %q, want it to contain %q", tl.Name, tl.Description, want)
			}
		}
		props := properties(t, tl)
		for key, want := range schemas {
			if key[0] == tl.Name && !strings.Contains(props[key[1]], want) {
				t.Errorf("%s %s = %q, want it to contain %q", key[0], key[1], props[key[1]], want)
			}
		}
	}
	for name := range descriptions {
		if !seen[name] {
			t.Errorf("%s is not registered", name)
		}
	}
}

// An agent with only the tools must reach the grant command after the
// explanation and the person's yes, and name the project's other clusters
// before a Kubernetes cluster is created.
func TestKubernetesToolsAskBeforeTheyAct(t *testing.T) {
	all := toolsByName(t, Options{})
	create, options := all["goship_create_cluster"], all["goship_list_kubernetes_options"]
	if create == nil || options == nil {
		t.Fatal("a Kubernetes tool is not registered")
	}
	const before = "With kubernetes, call goship_list_kubernetes_options first: when other_clusters is not empty, name those clusters to the person and get their yes before this call."
	if !strings.Contains(create.Description, before) {
		t.Errorf("goship_create_cluster description lacks %q", before)
	}
	const steps = "On Google Cloud, first tell the person what the permissions cover (the steps say it before the command) and give the command only after they said yes."
	if out := mustOutputSchema(t, options); !strings.Contains(string(out), steps) {
		t.Errorf("output schema %s lacks %q", out, steps)
	}
}

func mustOutputSchema(t *testing.T, tl *mcp.Tool) []byte {
	t.Helper()
	b, err := json.Marshal(tl.OutputSchema)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// An agent picks a tool by its description: the create tool must offer a
// server the person has, and the two new tools say what they are for.
func TestClusterServerToolsSayWhatTheyAreFor(t *testing.T) {
	all := toolsByName(t, Options{})
	for name, want := range map[string]string{
		"goship_create_cluster":      "server",
		"goship_retry_cluster":       "failed",
		"goship_new_cluster_command": "new command",
	} {
		tl := all[name]
		if tl == nil {
			t.Errorf("%s is not registered", name)
			continue
		}
		if !strings.Contains(tl.Description, want) {
			t.Errorf("%s description = %q, want it to contain %q", name, tl.Description, want)
		}
	}
	if tl := all["goship_create_cluster"]; tl != nil {
		props := properties(t, tl)
		if props["server"] != "true for a server the person already has; the answer carries a command to run on that server" {
			t.Errorf("server = %q", props["server"])
		}
		if !strings.Contains(props["host"], "automation") {
			t.Errorf("host = %q, want it to say it is for automation", props["host"])
		}
	}
}
