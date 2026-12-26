package deploy

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/coffeece/goship/internal/portal"
)

// ResolveCluster turns what a person types into the id of a cluster org can
// use: its own or a shared one. An id always wins; a name must be unique
// among them, and two clusters of that name are refused, naming both.
func ResolveCluster(ctx context.Context, client *portal.Client, org, ref string) (string, error) {
	c, err := FindCluster(ctx, client, org, ref)
	if err != nil {
		return "", err
	}
	return c.ID, nil
}

// FindCluster is ResolveCluster's match as the list gave it: its type and
// provider, without a second read.
func FindCluster(ctx context.Context, client *portal.Client, org, ref string) (*portal.Cluster, error) {
	clusters, err := client.Clusters(ctx, org)
	if err != nil {
		return nil, err
	}
	var named []portal.Cluster
	for i, c := range clusters {
		if c.ID == ref {
			return &clusters[i], nil
		}
		if c.Name == ref {
			named = append(named, c)
		}
	}
	switch len(named) {
	case 1:
		return &named[0], nil
	case 0:
		return nil, fmt.Errorf("no cluster %q in org %q; `goship clusters` (goship_list_clusters) lists them", ref, org)
	}
	ids := make([]string, len(named))
	for i, c := range named {
		ids[i] = c.ID
		if c.Shared {
			ids[i] += " (shared)"
		}
	}
	return nil, fmt.Errorf("more than one cluster named %q in org %q: %s; pass the id", ref, org, strings.Join(ids, ", "))
}

// ClusterTypeManaged is the wire type of a Kubernetes cluster the cloud
// provider runs in the customer's account; "kubernetes" is one the customer
// connected.
const ClusterTypeManaged = "managed"

// IsManaged says the cluster is a Kubernetes cluster the provider runs.
func IsManaged(c *portal.Cluster) bool { return c.Type == ClusterTypeManaged }

var providerNames = map[string]string{
	"gcp":          "Google Cloud",
	"aws":          "AWS",
	"digitalocean": "DigitalOcean",
	"hetzner":      "Hetzner Cloud",
	"latitude":     "Latitude.sh",
	"vultr":        "Vultr",
}

// ProviderName is a cloud provider's name in a sentence: "Google Cloud" for
// gcp, "cloud provider" for one this CLI does not know.
func ProviderName(slug string) string {
	if name, ok := providerNames[slug]; ok {
		return name
	}
	return "cloud provider"
}

// ClusterProvider is the slug of the provider a cluster runs at, from the
// cluster or else its account; "" when neither says.
func ClusterProvider(c *portal.Cluster) string {
	if c.CloudProvider == "" && c.CloudAccount != nil {
		return c.CloudAccount.Provider
	}
	return c.CloudProvider
}

// ClusterTypeLabel is a cluster's TYPE cell: a managed cluster reads as
// "kubernetes (<provider>)", or "managed" when the answer names no provider;
// every other type is its wire value.
func ClusterTypeLabel(c *portal.Cluster) string {
	if !IsManaged(c) {
		return c.Type
	}
	if p := OneLine(ClusterProvider(c)); p != "" {
		return "kubernetes (" + p + ")"
	}
	return c.Type
}

// ClusterNodes is a managed cluster's nodes in words: "2 of 2 ready, scales
// to 4", "2 requested" while it is being made, or the count alone when the
// ready nodes were not read.
func ClusterNodes(c *portal.Cluster) string {
	count := c.NodeCount
	if count == 0 {
		count = c.NodeMin
	}
	line := strconv.Itoa(count)
	switch {
	case clusterInstalling(c):
		line += " requested"
	case c.NodesReady > 0:
		line = fmt.Sprintf("%d of %d ready", c.NodesReady, count)
	}
	if c.NodeMax > c.NodeMin {
		line += fmt.Sprintf(", scales to %d", c.NodeMax)
	}
	return line
}

// clusterInstalling is a cluster not up yet, or whose installation failed:
// its count is the one asked for. A failed removal is a cluster that ran.
func clusterInstalling(c *portal.Cluster) bool {
	switch c.Status {
	case "creating", "provisioning", "pending":
		return true
	case "error":
		return c.FailureCode != "removal_failed"
	}
	return false
}

// ClusterHealth is the sentence for a managed cluster's health_code, "" when
// there is none; a code this CLI does not know is given as it is.
func ClusterHealth(c *portal.Cluster) string {
	p := ProviderName(ClusterProvider(c))
	version := "a version"
	if v := OneLine(c.KubernetesVersion); v != "" {
		version = v
	}
	switch c.HealthCode {
	case "":
		return ""
	case "lost_access":
		return "GoShip lost access to this cluster: reconnect the " + p + " account in Settings, Cloud accounts."
	case "deploys_blocked":
		return "Deploys and app changes on this cluster do not work right now; apps that are running are not affected, and GoShip keeps trying to fix it."
	case "unreachable":
		return "GoShip cannot reach this cluster right now."
	case "provider_updating":
		return capitalize(p) + " is updating this cluster; GoShip cannot reach it until the update ends."
	case "gone_at_provider":
		return "This cluster no longer exists at " + p + "; remove it from GoShip."
	case "kubernetes_newer":
		return "This cluster runs Kubernetes " + version + ", newer than GoShip has tested."
	case "kubernetes_older":
		return "This cluster runs Kubernetes " + version + ", older than GoShip supports."
	}
	return OneLine(c.HealthCode)
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// GCPProjectID is Google's own rule for a project id, checked before one is
// put in a command line.
var GCPProjectID = regexp.MustCompile(`^[a-z][a-z0-9-]{4,28}[a-z0-9]$`)

// awsRegion is the shape of an AWS region, checked before one is put in a
// link.
var awsRegion = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-[0-9]+$`)

// GCPKubernetesConnect gives a Google Cloud connection the Kubernetes
// permissions from the terminal.
const GCPKubernetesConnect = "goship cloud connect gcp --kubernetes"

// GCPKubernetesScope is what the Kubernetes permissions of GoShip's role
// cover in a Google Cloud project, said before they are asked for.
const GCPKubernetesScope = "GoShip can then create Kubernetes clusters in the project, and through Google's API it changes and deletes " +
	"only the clusters whose name starts with goship-. Inside a cluster Google gives no way to limit access by name, " +
	"so the role's Kubernetes permissions hold in every Kubernetes cluster of the project."

// AccountUpdateSteps are the lines that say how to give a cloud account's
// connection what a feature needs, the update the API answered with;
// account is the connection's label. Each is one clean line, whatever the
// fields hold.
func AccountUpdateSteps(provider, account string, u *portal.AccountUpdate) []string {
	if u == nil {
		return nil
	}
	provider, account = OneLine(provider), OneLine(account)
	if !u.CanReconnect {
		return []string{"Ask an organization owner to update the " + account + " connection."}
	}
	switch u.Method {
	case "google_oauth", "gcp_command":
		command := GCPKubernetesConnect
		if GCPProjectID.MatchString(u.ProjectID) {
			command += " --gcp-project " + u.ProjectID
		}
		// What the permissions cover comes before the command, so the
		// steps given as written ask before they grant.
		return []string{"The update gives GoShip's role the Kubernetes permissions. " + GCPKubernetesScope, "If you agree, give them from the terminal:", command}
	case "aws_stack":
		steps := []string{"In the GoShip stack in AWS: Update, Replace current template, Amazon S3 URL, paste the template link, then Next, Next and Submit."}
		if awsRegion.MatchString(u.StackRegion) {
			steps = append(steps, "The stack: https://"+u.StackRegion+".console.aws.amazon.com/cloudformation/home?region="+u.StackRegion+"#/stacks?filteringText=GoShip")
		}
		if link := OneLine(u.TemplateURL); link != "" {
			steps = append(steps, "The template link: "+link)
		}
		return steps
	case "aws_keys":
		return []string{"Connect access keys that allow it: goship cloud connect aws --access-keys-stdin"}
	case "digitalocean_oauth":
		return []string{"Connect the account again: goship cloud connect digitalocean"}
	case "api_key":
		return []string{fmt.Sprintf("Replace its token with one that allows it: goship cloud connect %s --account %q", provider, account)}
	}
	return nil
}

// ManagedRemoval is what removing a managed cluster does, to put in a
// question or a refusal: "deletes it in your Google Cloud account, with its
// load balancer and disks".
func ManagedRemoval(c *portal.Cluster) string {
	return "deletes it in your " + ProviderName(ClusterProvider(c)) + " account, with its load balancer and disks"
}

// ErrKubernetesNotOffered is a GoShip without the Kubernetes options route.
var ErrKubernetesNotOffered = errors.New("this GoShip does not offer Kubernetes clusters yet")

// KubernetesOptions reads whether an account can have a Kubernetes cluster
// the provider runs, in region when one is given. A GoShip that does not know
// the route would read a create as a machine's, so a create asks it first.
// Not ready is an answer, for the caller to say how to update the
// connection; ready with no version GoShip supports is refused with the
// API's sentence.
func KubernetesOptions(ctx context.Context, client *portal.Client, org, accountID, region string) (*portal.KubernetesOptions, error) {
	o, err := client.KubernetesOptions(ctx, org, accountID, region)
	if portal.IsNotFound(err) {
		return nil, ErrKubernetesNotOffered
	}
	if err != nil {
		return nil, err
	}
	if o.Ready && o.Version == "" && o.Message != "" {
		return nil, KubernetesRefusal(OneLine(o.Message))
	}
	return o, nil
}

// KubernetesRefusal is the API's sentence for an account that is ready but
// offers no Kubernetes version GoShip supports.
type KubernetesRefusal string

func (r KubernetesRefusal) Error() string { return string(r) }

// KubernetesUpdateLines say how to give an account that is not ready what a
// Kubernetes cluster needs: the API's sentence, the steps for its update and
// the dashboard page that does the same, each one clean line.
func KubernetesUpdateLines(account *portal.CloudAccount, o *portal.KubernetesOptions, dashboard, org string) []string {
	first := OneLine(o.Message)
	if first == "" {
		first = "The " + OneLine(account.Label) + " connection does not allow Kubernetes clusters yet."
	}
	u := o.Update
	// A Google connection is updated the same way whatever the answer
	// names, so the terminal's way is given even when it names none.
	if account.Provider == "gcp" {
		g := portal.AccountUpdate{Method: "gcp_command", ProjectID: account.ProjectID, CanReconnect: true}
		if u != nil {
			g.CanReconnect = u.CanReconnect
			if u.ProjectID != "" {
				g.ProjectID = u.ProjectID
			}
		}
		u = &g
	}
	lines := append([]string{first}, AccountUpdateSteps(account.Provider, account.Label, u)...)
	return append(lines, "Or update it from the dashboard: "+dashboard+"/orgs/"+org+"/clusters/new")
}

// KubernetesUpdateHint is how to give a Google Cloud connection the
// Kubernetes permissions from the terminal, for a cluster that failed for
// the lack of them; "" for any other cluster or failure.
func KubernetesUpdateHint(c *portal.Cluster) string {
	if !IsManaged(c) || ClusterProvider(c) != "gcp" || c.FailureCode != "account_needs_update" {
		return ""
	}
	return GCPKubernetesUpdateHint
}

// GCPKubernetesUpdateHint is the line that follows a Google Cloud refusal
// for the lack of the Kubernetes permissions.
const GCPKubernetesUpdateHint = "Update the connection from the terminal: " + GCPKubernetesConnect

// ProviderError is an API answer about an account or a cluster of a known
// cloud provider: a hint about the answer's code may need to know which.
// It reads as the answer and keeps it in the chain.
type ProviderError struct {
	Provider string
	Err      error
}

func (e *ProviderError) Error() string { return e.Err.Error() }
func (e *ProviderError) Unwrap() error { return e.Err }

// WithProvider marks err as about an account or cluster of provider; nil
// stays nil.
func WithProvider(provider string, err error) error {
	if err == nil {
		return nil
	}
	return &ProviderError{Provider: provider, Err: err}
}

// AccountNeedsUpdateHint is GCPKubernetesUpdateHint for a refusal coded
// account_needs_update about a Google Cloud account or cluster; "" when the
// provider is another or was not known, so no Google command reaches
// another provider's refusal.
func AccountNeedsUpdateHint(err error) string {
	if portal.ErrorCode(err) != "account_needs_update" {
		return ""
	}
	if p, ok := errors.AsType[*ProviderError](err); !ok || p.Provider != "gcp" {
		return ""
	}
	return GCPKubernetesUpdateHint
}

// OtherClustersNotice is what a person hears before giving GoShip the
// Kubernetes permissions or creating a cluster in a project that holds
// clusters GoShip did not create; "" when it holds none or they could not
// be listed. Each name is one clean line's worth of text.
func OtherClustersNotice(o *portal.KubernetesOptions) string {
	if o == nil || len(o.OtherClusters) == 0 {
		return ""
	}
	names := make([]string, len(o.OtherClusters))
	for i, n := range o.OtherClusters {
		names[i] = OneLine(n)
	}
	list := strings.Join(names, ", ")
	if o.OtherClustersTotal != nil && *o.OtherClustersTotal > len(names) {
		list += fmt.Sprintf(" and %d more", *o.OtherClustersTotal-len(names))
	}
	return "This project has clusters GoShip did not create: " + list + ". Google gives no way to limit GoShip's access " +
		"inside a cluster by name, so GoShip's role can administer these too. Use a project of its own for GoShip's " +
		"clusters if that matters to you."
}
