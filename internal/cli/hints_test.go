package cli

import (
	"errors"
	"fmt"
	"testing"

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
