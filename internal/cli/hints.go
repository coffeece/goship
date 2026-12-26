package cli

import (
	"github.com/coffeece/goship/internal/deploy"
	"github.com/coffeece/goship/internal/portal"
)

// ErrorHint is what to do next about an error the API named, printed after its
// code; "" when there is nothing to add to the API's own sentence.
func ErrorHint(err error) string {
	switch portal.ErrorCode(err) {
	case "no_cluster":
		return "Add a cluster with goship cluster create: a server you already have (--host and --ssh-key) " +
			"or a cloud account (--cloud, --region and --size). An organization owner or admin can add it."
	case "account_needs_update":
		return deploy.AccountNeedsUpdateHint(err)
	}
	return ""
}
