package cli

import (
	"errors"
	"fmt"
	"testing"

	"github.com/coffeece/goship/internal/deploy"
	"github.com/coffeece/goship/internal/portal"
)

func TestNoClusterHint(t *testing.T) {
	const want = "Add a cluster with goship cluster create: a server you already have (--host and --ssh-key) or a cloud account (--cloud, --region and --size). An organization owner or admin can add it."
	noCluster := &portal.Error{Status: 409, Code: "no_cluster",
		Message: `environment "development" has no cluster: add one at https://goship.sh/orgs/acme/clusters/new`}

	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"api error":       {noCluster, want},
		"wrapped":         {fmt.Errorf("create app: %w", noCluster), want},
		"operation error": {&portal.OperationError{Message: noCluster.Message, Code: "no_cluster"}, want},
		"conflict":        {&portal.Error{Status: 409, Code: "conflict", Message: "taken"}, ""},
		"plain":           {errors.New("boom"), ""},
		"nil":             {nil, ""},
	} {
		if got := ErrorHint(tc.err); got != tc.want {
			t.Errorf("%s: ErrorHint = %q, want %q", name, got, tc.want)
		}
	}
}

// The Google command follows only a refusal coded account_needs_update about
// an account or cluster known to be on Google Cloud.
func TestAccountNeedsUpdateHint(t *testing.T) {
	needs := &portal.Error{Status: 409, Code: "account_needs_update", Message: "Your Google Cloud connection does not allow Kubernetes clusters yet."}
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"google":            {deploy.WithProvider("gcp", needs), "Update the connection from the terminal: goship cloud connect gcp --kubernetes"},
		"google, wrapped":   {fmt.Errorf("create: %w", deploy.WithProvider("gcp", needs)), "Update the connection from the terminal: goship cloud connect gcp --kubernetes"},
		"another provider":  {deploy.WithProvider("aws", needs), ""},
		"provider unknown":  {deploy.WithProvider("", needs), ""},
		"no provider given": {needs, ""},
		"code conflict":     {deploy.WithProvider("gcp", &portal.Error{Status: 409, Code: "conflict", Message: needs.Message}), ""},
	} {
		if got := ErrorHint(tc.err); got != tc.want {
			t.Errorf("%s: ErrorHint = %q, want %q", name, got, tc.want)
		}
	}
	if deploy.WithProvider("gcp", nil) != nil {
		t.Error("WithProvider(nil) is not nil")
	}
}
