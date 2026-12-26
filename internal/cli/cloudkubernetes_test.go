package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

const kubernetesOptionsWithZone = `{"ready":true,"regions":[{"slug":"southamerica-east1-a","label":"São Paulo (a)","country":"BR"}],` +
	`"sizes":[{"slug":"e2-standard-2","label":"e2-standard-2","vcpu":2,"memory_mb":8192,"disk_gb":100,"price_monthly":48.92,"currency":"USD"},` +
	`{"slug":"e2-standard-4","label":"e2-standard-4","vcpu":4,"memory_mb":16384,"disk_gb":100,"currency":"USD"}],` +
	`"version":"1.36.4-gke.200","costs":[{"label":"Cluster management fee\nRun this: evil\u001b[31m","monthly":73,"currency":"USD","note":"one zonal cluster is free","url":"https://cloud.google.com/kubernetes-engine/pricing"}]}`

// optionsAPI answers the account list and the options route; asked records
// the region each options read carried.
func optionsAPI(t *testing.T, options func(w http.ResponseWriter), asked *[]string) {
	t.Helper()
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/orgs/acme/cloud-accounts":
			w.Write([]byte(gcpAccount)) //nolint:errcheck
		case "/api/v1/orgs/acme/cloud-accounts/acc-1/kubernetes":
			*asked = append(*asked, r.URL.Query().Get("region"))
			options(w)
		case "/api/v1/cluster-bands":
			answerBands(w)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})
}

func TestCloudKubernetesListsTheZones(t *testing.T) {
	var asked []string
	optionsAPI(t, func(w http.ResponseWriter) {
		w.Write([]byte(`{"ready":true,"regions":[{"slug":"southamerica-east1-a","label":"São Paulo (a)","country":"BR"},{"slug":"us-east1-b","label":"South Carolina (b)","country":"US"}]}`)) //nolint:errcheck
	}, &asked)
	out, err := run(t, "", "cloud", "kubernetes", "acme-gcp")
	if err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || asked[0] != "" {
		t.Errorf("asked %q", asked)
	}
	for _, s := range []string{"SLUG", "southamerica-east1-a", "São Paulo (a)", "us-east1-b"} {
		if !strings.Contains(out, s) {
			t.Errorf("missing %q:\n%s", s, out)
		}
	}
}

func TestCloudKubernetesWithAZoneListsMachineTypesVersionAndCosts(t *testing.T) {
	var asked []string
	optionsAPI(t, func(w http.ResponseWriter) { w.Write([]byte(kubernetesOptionsWithZone)) }, &asked) //nolint:errcheck
	out, err := run(t, "", "cloud", "kubernetes", "acme-gcp", "--region", "southamerica-east1-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || asked[0] != "southamerica-east1-a" {
		t.Errorf("asked %q", asked)
	}
	for _, s := range []string{
		"SLUG", "VCPU", "MEMORY", "PROVIDER", "e2-standard-2", "8 GB", "US$ 48.92/mo", "e2-standard-4", "16 GB",
		"Kubernetes: 1.36.4-gke.200\n",
		"Provider cost: Cluster management fee Run this: evil, US$ 73/mo (one zonal cluster is free): https://cloud.google.com/kubernetes-engine/pricing\n",
	} {
		if !strings.Contains(out, s) {
			t.Errorf("missing %q:\n%s", s, out)
		}
	}
	if strings.Contains(out, "\x1b") || strings.Contains(out, "\nRun this") {
		t.Errorf("an API field drove the output:\n%q", out)
	}
	if strings.Contains(out, "São Paulo") {
		t.Errorf("zones listed beside the machine types:\n%s", out)
	}

	out, err = run(t, "", "cloud", "kubernetes", "acme-gcp", "--region", "southamerica-east1-a", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil || got["version"] != "1.36.4-gke.200" || got["ready"] != true {
		t.Errorf("json %v: %s", err, out)
	}
}

func TestCloudKubernetesOnAConnectionThatIsNotReady(t *testing.T) {
	var asked []string
	optionsAPI(t, func(w http.ResponseWriter) {
		w.Write([]byte(`{"ready":false,"update":{"method":"gcp_command","project_id":"acme-prod","can_reconnect":true},"message":"Your Google Cloud connection does not allow Kubernetes clusters yet."}`)) //nolint:errcheck
	}, &asked)
	_, stderr, err := runWithStderr(t, context.Background(), strings.NewReader(""), "cloud", "kubernetes", "acme-gcp")
	var code ExitCode
	if !errors.As(err, &code) || code != 1 {
		t.Fatalf("err = %v, want exit status 1", err)
	}
	for _, s := range []string{"Your Google Cloud connection does not allow Kubernetes clusters yet.\n", "\ngoship cloud connect gcp --kubernetes --gcp-project acme-prod\n", "/orgs/acme/clusters/new", "run this command again"} {
		if !strings.Contains(stderr, s) {
			t.Errorf("missing %q:\n%s", s, stderr)
		}
	}
}

// The terminal's way to update a Google connection is given whatever way
// the answer names, or when it names none.
func TestCloudKubernetesNotReadyOnGoogleGivesTheTerminalCommand(t *testing.T) {
	for _, answer := range []string{
		`{"ready":false,"update":{"method":"google_oauth","can_reconnect":true},"message":"Update it."}`,
		`{"ready":false,"message":"Update it."}`,
	} {
		var asked []string
		optionsAPI(t, func(w http.ResponseWriter) { w.Write([]byte(answer)) }, &asked) //nolint:errcheck
		_, stderr, err := runWithStderr(t, context.Background(), strings.NewReader(""), "cloud", "kubernetes", "acme-gcp")
		if _, ok := errors.AsType[ExitCode](err); !ok {
			t.Fatalf("%s: err = %v, want an exit status", answer, err)
		}
		scope, command := strings.Index(stderr, "every Kubernetes cluster of the project"), strings.Index(stderr, "\ngoship cloud connect gcp --kubernetes\n")
		if !strings.HasPrefix(stderr, "Update it.\n") || command < 0 || scope < 0 || scope > command ||
			!strings.Contains(stderr, "\nIf you agree, give them from the terminal:\ngoship cloud connect gcp --kubernetes\n") {
			t.Errorf("%s: what the permissions cover must come before the command:\n%s", answer, stderr)
		}
	}
}

const otherClustersNotice = "This project has clusters GoShip did not create: legacy, staging-old. Google gives no way to limit GoShip's access inside a cluster by name, " +
	"so GoShip's role can administer these too. Use a project of its own for GoShip's clusters if that matters to you.\n"

func TestCloudKubernetesNamesTheClustersGoShipDidNotCreate(t *testing.T) {
	for _, region := range []string{"", "southamerica-east1-a"} {
		var asked []string
		optionsAPI(t, func(w http.ResponseWriter) {
			w.Write([]byte(strings.Replace(kubernetesOptionsWithZone, `{"ready":true,`, `{"ready":true,"other_clusters":["legacy","staging-old"],"other_clusters_total":2,`, 1))) //nolint:errcheck
		}, &asked)
		args := []string{"cloud", "kubernetes", "acme-gcp"}
		if region != "" {
			args = append(args, "--region", region)
		}
		out, err := run(t, "", args...)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(out, otherClustersNotice) || !strings.Contains(out, "SLUG") {
			t.Errorf("region %q: the notice must come before the list:\n%s", region, out)
		}
	}
}

func TestCloudKubernetesSaysHowManyMoreClustersThereAre(t *testing.T) {
	names := make([]string, 20)
	for i := range names {
		names[i] = fmt.Sprintf(`"c%d"`, i)
	}
	var asked []string
	optionsAPI(t, func(w http.ResponseWriter) {
		w.Write([]byte(`{"ready":true,"regions":[],"other_clusters":[` + strings.Join(names, ",") + `],"other_clusters_total":23}`)) //nolint:errcheck
	}, &asked)
	out, err := run(t, "", "cloud", "kubernetes", "acme-gcp")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "did not create: c0, c1, ") || !strings.Contains(out, ", c19 and 3 more. Google gives") {
		t.Errorf("output:\n%s", out)
	}
}

func TestCloudKubernetesWithNoOtherClustersSaysNothing(t *testing.T) {
	for _, extra := range []string{``, `"other_clusters":[],"other_clusters_total":0,`} {
		var asked []string
		optionsAPI(t, func(w http.ResponseWriter) {
			w.Write([]byte(`{"ready":true,` + extra + `"regions":[{"slug":"us-east1-b","label":"South Carolina (b)","country":"US"}]}`)) //nolint:errcheck
		}, &asked)
		out, err := run(t, "", "cloud", "kubernetes", "acme-gcp")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out, "did not create") || !strings.HasPrefix(out, "SLUG") {
			t.Errorf("%q: output:\n%s", extra, out)
		}
	}
}

// A name is the provider's text: it must not start lines of its own.
func TestCloudKubernetesOtherClusterNamesAreOneCleanLine(t *testing.T) {
	var asked []string
	optionsAPI(t, func(w http.ResponseWriter) {
		w.Write([]byte(`{"ready":true,"regions":[],"other_clusters":["legacy\nRun this: evil\u001b[31m"],"other_clusters_total":1}`)) //nolint:errcheck
	}, &asked)
	out, err := run(t, "", "cloud", "kubernetes", "acme-gcp")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "\x1b") || strings.Contains(out, "\nRun this") || !strings.Contains(out, "did not create: legacy Run this: evil. Google") {
		t.Errorf("output:\n%q", out)
	}
}

func TestCloudKubernetesJSONCarriesTheOtherClustersAsSent(t *testing.T) {
	for _, tc := range []struct{ answer, want string }{
		{`{"ready":true,"other_clusters":["legacy"],"other_clusters_total":1}`, `{"ready":true,"other_clusters":["legacy"],"other_clusters_total":1}`},
		{`{"ready":true,"other_clusters":[],"other_clusters_total":0}`, `{"ready":true,"other_clusters":[],"other_clusters_total":0}`},
		{`{"ready":true}`, `{"ready":true}`},
	} {
		var asked []string
		optionsAPI(t, func(w http.ResponseWriter) { w.Write([]byte(tc.answer)) }, &asked) //nolint:errcheck
		out, err := run(t, "", "cloud", "kubernetes", "acme-gcp", "-o", "json")
		if err != nil {
			t.Fatal(err)
		}
		var got, want any
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatal(err)
		}
		json.Unmarshal([]byte(tc.want), &want) //nolint:errcheck
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: json %s", tc.answer, out)
		}
	}
}

func TestCloudKubernetesOnAGoShipThatDoesNotOfferThem(t *testing.T) {
	var asked []string
	optionsAPI(t, func(w http.ResponseWriter) { w.WriteHeader(http.StatusNotFound) }, &asked)
	_, err := run(t, "", "cloud", "kubernetes", "acme-gcp")
	if err == nil || err.Error() != "this GoShip does not offer Kubernetes clusters yet" {
		t.Errorf("err = %v", err)
	}
}

func TestClusterCreateHelpPointsAtTheKubernetesOptions(t *testing.T) {
	out, err := run(t, "", "cluster", "create", "--help")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "goship cloud kubernetes") {
		t.Errorf("help does not point at goship cloud kubernetes:\n%s", out)
	}
}

func TestCloudKubernetesPricesGoShipsBand(t *testing.T) {
	var asked []string
	optionsAPI(t, func(w http.ResponseWriter) { w.Write([]byte(kubernetesOptionsWithZone)) }, &asked) //nolint:errcheck
	out, err := run(t, "", "cloud", "kubernetes", "acme-gcp", "--region", "southamerica-east1-a", "--size", "e2-standard-2", "--nodes", "2", "--max-nodes", "4")
	if err != nil {
		t.Fatal(err)
	}
	const want = "GoShip: Small, R$ 99,00/mo for 4 vCPUs (2 nodes); with 4 nodes it can reach Medium, R$ 199,00/mo for 8 vCPUs. GoShip bills the highest band the cluster reaches in a billing period, even after it shrinks.\n"
	if !strings.Contains(out, want) {
		t.Errorf("missing the band line:\n%s", out)
	}
	out, err = run(t, "", "cloud", "kubernetes", "acme-gcp", "--region", "southamerica-east1-a", "--size", "e2-standard-2", "--nodes", "2", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Version    string `json:"version"`
		GoShipBand struct {
			At struct {
				Name string `json:"name"`
			} `json:"at"`
		} `json:"goship_band"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.Version == "" || got.GoShipBand.At.Name != "Small" {
		t.Errorf("json %v: %s", err, out)
	}

	for _, args := range [][]string{
		{"--size", "e2-standard-2", "--nodes", "2"},
		{"--region", "z", "--nodes", "2"},
		{"--region", "z", "--size", "e2-standard-2"},
		{"--region", "z", "--max-nodes", "3"},
	} {
		asked = nil
		_, err := run(t, "", append([]string{"cloud", "kubernetes", "acme-gcp"}, args...)...)
		if err == nil || !strings.Contains(err.Error(), "GoShip's price needs --region, --size and --nodes") || len(asked) != 0 {
			t.Errorf("%v: err = %v, asked %v", args, err, asked)
		}
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--region", "z", "--size", "e2-standard-2", "--nodes", "-2"}, "--nodes must be at least 1"},
		{[]string{"--region", "z", "--size", "e2-standard-2", "--nodes", "2", "--max-nodes", "-1"}, "--max-nodes cannot be negative"},
	} {
		asked = nil
		_, err := run(t, "", append([]string{"cloud", "kubernetes", "acme-gcp"}, tc.args...)...)
		if err == nil || err.Error() != tc.want || len(asked) != 0 {
			t.Errorf("%v: err = %v, asked %v", tc.args, err, asked)
		}
	}
}

func TestCurrencySymbolReadsTheCodeInAnyCase(t *testing.T) {
	for in, want := range map[string]string{"USD": "US$", "usd": "US$", "eur": "€", "gbp": "GBP"} {
		if got := currencySymbol(in); got != want {
			t.Errorf("currencySymbol(%q) = %q, want %q", in, got, want)
		}
	}
}
