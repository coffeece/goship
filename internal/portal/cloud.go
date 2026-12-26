package portal

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"
)

type CloudProvider struct {
	Name          string `json:"name" table:"NAME"`
	Label         string `json:"label" table:"LABEL"`
	Kind          string `json:"kind" table:"KIND"`
	Status        string `json:"status" table:"STATUS"`
	KeyDocsURL    string `json:"key_docs_url"`
	AcceptsAPIKey bool   `json:"accepts_api_key"`
}

type CloudAccount struct {
	ID           string     `json:"id" table:"ID"`
	Provider     string     `json:"provider" table:"PROVIDER"`
	Label        string     `json:"label" table:"LABEL"`
	Kind         string     `json:"kind" table:"KIND"`
	RoleARN      string     `json:"role_arn,omitempty"`
	ProjectID    string     `json:"project_id,omitempty"`
	Status       string     `json:"status" table:"STATUS"`
	NodeCount    int        `json:"node_count" table:"CLUSTERS"`
	ErrorMessage string     `json:"error_message,omitempty"`
	LastUsedAt   *time.Time `json:"last_used_at,omitempty"`
}

type CloudRegion struct {
	Slug    string `json:"slug" table:"SLUG"`
	Label   string `json:"label" table:"LABEL"`
	Country string `json:"country" table:"COUNTRY"`
}

type CloudSize struct {
	Slug         string   `json:"slug" table:"SLUG"`
	VCPU         int      `json:"vcpu" table:"VCPU"`
	MemoryMB     int      `json:"memory_mb"`
	DiskGB       int      `json:"disk_gb"`
	PriceMonthly *float64 `json:"price_monthly"`
	Currency     string   `json:"currency"`
	Band         *struct {
		Slug       string `json:"slug"`
		PriceCents int    `json:"price_cents"`
		Currency   string `json:"currency"`
	} `json:"band,omitempty"`
}

type ConnectTicket struct {
	Status  string        `json:"status"`
	Error   string        `json:"error,omitempty"`
	Account *CloudAccount `json:"account,omitempty"`
}

// AWSSetup is what the role path needs: the CloudFormation quick-create
// link, the external id the stack must carry and GoShip's account id.
type AWSSetup struct {
	LaunchURL       string `json:"launch_url"`
	ExternalID      string `json:"external_id"`
	GoShipAccountID string `json:"goship_account_id"`
	OneClick        bool   `json:"one_click"`
}

// KubernetesOptions is what an account can be offered for a Kubernetes
// cluster the provider runs. Ready false carries Update, how to give the
// connection what it lacks; the rest comes only when it is ready, Sizes,
// Version and Costs only for a region asked for. OtherClusters names the
// project's clusters GoShip did not create (at most 20, of
// OtherClustersTotal); both are absent when the provider's list could not
// be read, which is not the same as an empty list.
type KubernetesOptions struct {
	Ready   bool             `json:"ready"`
	Update  *AccountUpdate   `json:"update,omitempty"`
	Regions []CloudRegion    `json:"regions,omitempty"`
	Sizes   []KubernetesSize `json:"sizes,omitempty"`
	Version string           `json:"version,omitempty"`
	Costs   []KubernetesCost `json:"costs,omitempty"`
	Message string           `json:"message,omitempty"`

	OtherClusters      []string `json:"other_clusters,omitzero"`
	OtherClustersTotal *int     `json:"other_clusters_total,omitempty"`
}

// KubernetesSize is a node's machine type; it carries no GoShip band.
type KubernetesSize struct {
	CloudSize
	Label string `json:"label"`
}

// KubernetesCost is a fixed cost the provider bills the account for the
// cluster itself.
type KubernetesCost struct {
	Label    string   `json:"label"`
	Monthly  *float64 `json:"monthly"`
	Currency string   `json:"currency"`
	Note     string   `json:"note,omitempty"`
	URL      string   `json:"url,omitempty"`
}

// AccountUpdate is how a connection is given what a feature needs: Method
// names the way (google_oauth, gcp_command, aws_stack, aws_keys,
// digitalocean_oauth, api_key), with what that way needs.
type AccountUpdate struct {
	Method       string `json:"method"`
	TemplateURL  string `json:"template_url,omitempty"`
	StackRegion  string `json:"stack_region,omitempty"`
	ProjectID    string `json:"project_id,omitempty"`
	CanReconnect bool   `json:"can_reconnect"`
}

func (c *Client) KubernetesOptions(ctx context.Context, org, accountID, region string) (*KubernetesOptions, error) {
	var o KubernetesOptions
	path := cloudAccountsPath(org) + "/" + esc(accountID) + "/kubernetes"
	if region != "" {
		path += "?" + url.Values{"region": {region}}.Encode()
	}
	return &o, c.get(ctx, path, &o)
}

func (c *Client) CloudProviders(ctx context.Context) ([]CloudProvider, error) {
	var providers []CloudProvider
	return providers, c.get(ctx, "/cloud/providers", &providers)
}

func (c *Client) CloudAccounts(ctx context.Context, org string) ([]CloudAccount, error) {
	var accounts []CloudAccount
	return accounts, c.get(ctx, cloudAccountsPath(org), &accounts)
}

// CloudAWSSetup returns the org's AWS setup, or nil when this GoShip cannot
// assume roles (the API answers 404) and only access keys can connect.
func (c *Client) CloudAWSSetup(ctx context.Context, org string) (*AWSSetup, error) {
	var setup AWSSetup
	err := c.get(ctx, cloudAccountsPath(org)+"/aws/setup", &setup)
	var apiErr *Error
	if errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &setup, nil
}

func (c *Client) ConnectCloudAWSRole(ctx context.Context, org, label, roleARN string) (*CloudAccount, error) {
	var account CloudAccount
	body := map[string]any{"provider": "aws", "label": label, "role_arn": roleARN}
	return &account, c.post(ctx, cloudAccountsPath(org), body, &account)
}

func (c *Client) ConnectCloudAWSKeys(ctx context.Context, org, label, accessKeyID, secretAccessKey string) (*CloudAccount, error) {
	var account CloudAccount
	body := map[string]any{"provider": "aws", "label": label, "access_key_id": accessKeyID, "secret_access_key": secretAccessKey}
	return &account, c.post(ctx, cloudAccountsPath(org), body, &account)
}

// ConnectCloudAPIKey connects an API-key account. A non-empty accountID
// names the account whose key this one replaces: it keeps its id and the
// clusters on it.
func (c *Client) ConnectCloudAPIKey(ctx context.Context, org, provider, label, apiKey, accountID string) (*CloudAccount, error) {
	var account CloudAccount
	body := map[string]any{"provider": provider, "label": label, "api_key": apiKey}
	if accountID != "" {
		body["account_id"] = accountID
	}
	return &account, c.post(ctx, cloudAccountsPath(org), body, &account)
}

func (c *Client) BeginCloudOAuth(ctx context.Context, org, provider string) (authorizeURL, ticket string, err error) {
	var result struct {
		AuthorizeURL string `json:"authorize_url"`
		Ticket       string `json:"ticket"`
	}
	if err := c.post(ctx, cloudAccountsPath(org)+"/"+esc(provider)+"/connect", nil, &result); err != nil {
		return "", "", err
	}
	return result.AuthorizeURL, result.Ticket, nil
}

// BeginCloudAWSConnect starts a one-click AWS connect: the console link the
// customer opens, and the ticket that completes when the stack reports back.
func (c *Client) BeginCloudAWSConnect(ctx context.Context, org string) (launchURL, ticket string, err error) {
	var out struct {
		LaunchURL string `json:"launch_url"`
		Ticket    string `json:"ticket"`
	}
	if err := c.post(ctx, cloudAccountsPath(org)+"/aws/connect", nil, &out); err != nil {
		return "", "", err
	}
	return out.LaunchURL, out.Ticket, nil
}

// GCPConnectStart is a guided Google Cloud connect: the setup command, the
// Cloud Shell to run it in, and the ticket that completes when the script
// reports back.
type GCPConnectStart struct {
	Ticket   string `json:"ticket"`
	Command  string `json:"command"`
	ShellURL string `json:"shell_url"`
}

// BeginCloudGCPConnect starts a guided Google Cloud connect; kubernetes asks
// for the Kubernetes permissions too. A plain begin sends no body at all.
func (c *Client) BeginCloudGCPConnect(ctx context.Context, org string, kubernetes bool) (*GCPConnectStart, error) {
	var body any
	if kubernetes {
		body = struct {
			Kubernetes bool `json:"kubernetes"`
		}{true}
	}
	var start GCPConnectStart
	return &start, c.post(ctx, cloudAccountsPath(org)+"/gcp/connect", body, &start)
}

// ConnectCloudGCP connects a Google Cloud project whose setup already ran.
func (c *Client) ConnectCloudGCP(ctx context.Context, org, label, projectNumber string) (*CloudAccount, error) {
	var account CloudAccount
	body := map[string]any{"provider": "gcp", "label": label, "project_number": projectNumber}
	return &account, c.post(ctx, cloudAccountsPath(org), body, &account)
}

func (c *Client) CloudConnectTicket(ctx context.Context, org, ticket string) (*ConnectTicket, error) {
	var t ConnectTicket
	return &t, c.get(ctx, cloudAccountsPath(org)+"/connect/"+esc(ticket), &t)
}

func (c *Client) DeleteCloudAccount(ctx context.Context, org, id string) error {
	return c.delete(ctx, cloudAccountsPath(org)+"/"+esc(id), nil)
}

func (c *Client) CloudRegions(ctx context.Context, org, accountID string) ([]CloudRegion, error) {
	var regions []CloudRegion
	return regions, c.get(ctx, cloudAccountsPath(org)+"/"+esc(accountID)+"/regions", &regions)
}

func (c *Client) CloudSizes(ctx context.Context, org, accountID, region string) ([]CloudSize, error) {
	var sizes []CloudSize
	query := url.Values{"region": {region}}.Encode()
	path := cloudAccountsPath(org) + "/" + esc(accountID) + "/sizes?" + query
	return sizes, c.get(ctx, path, &sizes)
}

// cloudAccountsPath is the organization's cloud accounts: they belong to the
// organization, whichever project asks.
func cloudAccountsPath(org string) string { return orgPath(org, "/cloud-accounts") }
