package deploy

import (
	"errors"
	"fmt"
	"strings"

	"github.com/coffeece/goship/internal/portal"
)

// ResizeReconnectHint turns a resize refused because the cloud account must
// be reconnected into an error that links the dashboard's resize page for
// the cluster.
func ResizeReconnectHint(dashboard, org, clusterID string, err error) error {
	return reconnectPageHint(dashboard, org, clusterID, "resize", err)
}

// ScaleReconnectHint is ResizeReconnectHint for a managed cluster's scale,
// linking its scale page.
func ScaleReconnectHint(dashboard, org, clusterID string, err error) error {
	return reconnectPageHint(dashboard, org, clusterID, "scale", err)
}

func reconnectPageHint(dashboard, org, clusterID, page string, err error) error {
	var apiErr *portal.Error
	if !errors.As(err, &apiErr) || apiErr.Code != "reconnect_required" {
		return err
	}
	return &reconnectHint{
		msg: fmt.Sprintf("%s. Reconnect it from the dashboard: %s/orgs/%s/clusters/%s/%s",
			strings.TrimRight(OneLine(apiErr.Message), "."), dashboard, org, clusterID, page),
		api: apiErr,
	}
}

// reconnectHint reads as the hint and keeps the API's answer in the chain,
// so its code still reaches the caller.
type reconnectHint struct {
	msg string
	api *portal.Error
}

func (e *reconnectHint) Error() string { return e.msg }
func (e *reconnectHint) Unwrap() error { return e.api }
