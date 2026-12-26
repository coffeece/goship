package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/coffeece/goship/internal/portal"
)

const (
	updateHint     = "Update the connection from the terminal: goship cloud connect gcp --kubernetes"
	updateSentence = "Your Google Cloud connection does not allow Kubernetes clusters yet. On the Add cluster page, choose this account and Kubernetes, run by Google Cloud, to update it; if the page offers no update, reconnect it in Settings, Cloud accounts. Then try again."
)

func refusal(w http.ResponseWriter, code string) {
	w.WriteHeader(http.StatusConflict)
	w.Write([]byte(`{"error":"` + updateSentence + `","code":"` + code + `"}`)) //nolint:errcheck
}

// accountUpdateAPI answers one cloud account of provider; options and
// create are the options route's and the create's answers.
func accountUpdateAPI(t *testing.T, provider string, options, create func(http.ResponseWriter)) *int {
	t.Helper()
	creates := 0
	stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/cloud-accounts":
			w.Write([]byte(`[{"id":"acc-1","provider":"` + provider + `","label":"acme-gcp","kind":"federated"}]`)) //nolint:errcheck
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/cluster-bands":
			answerBands(w)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/cloud-accounts/acc-1/kubernetes":
			options(w)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orgs/acme/clusters":
			creates++
			create(w)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})
	return &creates
}

func ready(w http.ResponseWriter) { w.Write([]byte(readyOptions)) } //nolint:errcheck

// checkRefusal: the API's sentence and code stay the error; the hint is the
// Google command only when wantHint.
func checkRefusal(t *testing.T, what string, err error, code string, wantHint bool) {
	t.Helper()
	if err == nil || err.Error() != updateSentence || portal.ErrorCode(err) != code {
		t.Errorf("%s: err = %v (code %q), want the API's sentence and code %q", what, err, portal.ErrorCode(err), code)
	}
	want := ""
	if wantHint {
		want = updateHint
	}
	if got := ErrorHint(err); got != want {
		t.Errorf("%s: hint = %q, want %q", what, got, want)
	}
}

func TestClusterCreateRefusedForTheKubernetesUpdateHintsOnlyOnGoogle(t *testing.T) {
	for _, tc := range []struct {
		provider, code string
		hint           bool
	}{
		{"gcp", "account_needs_update", true},
		{"aws", "account_needs_update", false},
		{"gcp", "conflict", false},
	} {
		accountUpdateAPI(t, tc.provider, ready, func(w http.ResponseWriter) { refusal(w, tc.code) })
		_, _, err := runWithStderr(t, context.Background(), strings.NewReader(""), kubernetesArgs...)
		checkRefusal(t, "create "+tc.provider+" "+tc.code, err, tc.code, tc.hint)
	}
}

func TestKubernetesOptionsRefusedForTheUpdateHintsOnlyOnGoogle(t *testing.T) {
	for _, tc := range []struct {
		provider, code string
		hint           bool
	}{
		{"gcp", "account_needs_update", true},
		{"aws", "account_needs_update", false},
		{"gcp", "conflict", false},
	} {
		refuse := func(w http.ResponseWriter) { refusal(w, tc.code) }
		creates := accountUpdateAPI(t, tc.provider, refuse, func(w http.ResponseWriter) { t.Error("created") })
		_, err := run(t, "", "cloud", "kubernetes", "acme-gcp")
		checkRefusal(t, "options "+tc.provider+" "+tc.code, err, tc.code, tc.hint)

		_, _, err = runWithStderr(t, context.Background(), strings.NewReader(""), kubernetesArgs...)
		checkRefusal(t, "create's options "+tc.provider+" "+tc.code, err, tc.code, tc.hint)
		if *creates != 0 {
			t.Errorf("%s: created %d", tc.provider, *creates)
		}
	}
}

func TestClusterScaleRefusedForTheKubernetesUpdateHintsOnlyOnGoogle(t *testing.T) {
	for _, tc := range []struct {
		clusters, code string
		hint           bool
	}{
		{managedClusters, "account_needs_update", true},
		{strings.Replace(managedClusters, `"cloud_provider":"gcp"`, `"cloud_provider":"aws"`, 1), "account_needs_update", false},
		{strings.Replace(managedClusters, `"cloud_provider":"gcp",`, ``, 1), "account_needs_update", false},
		{managedClusters, "conflict", false},
	} {
		stubAPIWithOrg(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/acme/clusters":
				w.Write([]byte(tc.clusters)) //nolint:errcheck
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orgs/acme/clusters/c1/scale":
				refusal(w, tc.code)
			default:
				t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			}
		})
		_, err := run(t, "", "cluster", "scale", "prod", "--nodes", "3")
		checkRefusal(t, "scale "+tc.code, err, tc.code, tc.hint)
	}
}

const otherClustersOptions = `{"ready":true,"other_clusters":["legacy","staging-old"],"other_clusters_total":2,` +
	`"regions":[{"slug":"southamerica-east1-a","label":"São Paulo (a)","country":"BR"}],` +
	`"sizes":[{"slug":"e2-standard-2","label":"e2-standard-2","vcpu":2,"memory_mb":8192,"disk_gb":100}],"version":"1.36.4-gke.200"}`

func created(w http.ResponseWriter) {
	w.WriteHeader(http.StatusAccepted)
	w.Write([]byte(`{"id":"c1","name":"prod","type":"managed","status":"creating","stage":"creating_cluster"}`)) //nolint:errcheck
}

// The person hears about the project's other clusters before the create,
// on stderr, with no question asked.
func TestClusterCreateKubernetesNamesTheOtherClustersFirst(t *testing.T) {
	for _, asJSON := range []bool{false, true} {
		creates := accountUpdateAPI(t, "gcp", func(w http.ResponseWriter) { w.Write([]byte(otherClustersOptions)) }, created) //nolint:errcheck
		args := append(append([]string{}, kubernetesArgs...), "--no-wait")
		if asJSON {
			args = append(args, "-o", "json")
		}
		out, stderr, err := runWithStderr(t, context.Background(), strings.NewReader(""), args...)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(stderr, otherClustersNotice) || strings.Contains(out, "did not create") || *creates != 1 {
			t.Errorf("asJSON=%v: creates %d, stdout %q, stderr %q", asJSON, *creates, out, stderr)
		}
		if asJSON && !validJSON(out) {
			t.Errorf("stdout is not JSON: %q", out)
		}
	}
}

func TestClusterCreateKubernetesSaysNothingWithoutOtherClusters(t *testing.T) {
	for _, answer := range []string{readyOptions, strings.Replace(readyOptions, `{"ready":true,`, `{"ready":true,"other_clusters":[],"other_clusters_total":0,`, 1)} {
		accountUpdateAPI(t, "gcp", func(w http.ResponseWriter) { w.Write([]byte(answer)) }, created) //nolint:errcheck
		out, stderr, err := runWithStderr(t, context.Background(), strings.NewReader(""), append(append([]string{}, kubernetesArgs...), "--no-wait")...)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(stderr+out, "did not create") {
			t.Errorf("stdout %q, stderr %q", out, stderr)
		}
	}
}

func validJSON(s string) bool {
	var v any
	return json.Unmarshal([]byte(s), &v) == nil
}
