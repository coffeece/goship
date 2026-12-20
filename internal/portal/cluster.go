package portal

import (
	"context"
	"strings"
	"time"
)

// ClusterRef names the cluster something runs on. Shared is true for GoShip's
// own cluster, which every organization may use.
type ClusterRef struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Shared bool   `json:"shared"`
}

// String is the cluster's name, which is what a table cell shows of it.
func (c ClusterRef) String() string { return c.Name }

// Cluster is a machine or Kubernetes cluster an environment can run on. For a
// shared cluster owned by another organization only ID, Name, Type, Status,
// Shared and Namespaced are filled in.
type Cluster struct {
	ID     string `json:"id" table:"ID"`
	Name   string `json:"name" table:"NAME"`
	Type   string `json:"type" table:"TYPE"`
	Status string `json:"status" table:"STATUS"`
	Host   string `json:"host" table:"HOST"`
	Port   int    `json:"port"`
	// Shared marks GoShip's own cluster; Namespaced that apps from different
	// projects are kept apart by namespace rather than by machine.
	Shared        bool   `json:"shared" table:"SHARED"`
	Namespaced    bool   `json:"namespaced"`
	ClusterName   string `json:"cluster_name"`
	ErrorMessage  string `json:"error_message,omitempty"`
	Stage         string `json:"stage,omitempty"`
	CloudProvider string `json:"cloud_provider,omitempty"`
	CloudServerID string `json:"cloud_server_id,omitempty"`
	CloudRegion   string `json:"cloud_region,omitempty"`
	CloudSize     string `json:"cloud_size,omitempty"`
	ResizeFrom    string `json:"resize_from,omitempty"`
	ResizeTarget  string `json:"resize_target,omitempty"`
	ResizeMessage string `json:"resize_message,omitempty"`

	// A Kubernetes cluster the cloud provider runs (Type "managed"): the
	// nodes asked for, NodeMin != NodeMax meaning it scales between them;
	// NodesReady only on a single read, 0 when unread. CloudClusterID is its
	// name at the provider and HealthCode the one condition to tell about.
	APIEndpoint       string `json:"api_endpoint,omitempty"`
	CloudClusterID    string `json:"cloud_cluster_id,omitempty"`
	NodeCount         int    `json:"node_count,omitempty"`
	NodeMin           int    `json:"node_min,omitempty"`
	NodeMax           int    `json:"node_max,omitempty"`
	NodesReady        int    `json:"nodes_ready,omitempty"`
	KubernetesVersion string `json:"kubernetes_version,omitempty"`
	CanScale          bool   `json:"can_scale,omitempty"`
	HealthCode        string `json:"health_code,omitempty"`

	CloudAccount *struct {
		ID       string `json:"id"`
		Provider string `json:"provider"`
		Label    string `json:"label"`
	} `json:"cloud_account,omitempty"`
	// Environments are the organization's environments pointing at the
	// cluster; EnvironmentsNotPointed, on create, the ones the API meant to
	// point at it and could not.
	Environments           []string                `json:"environments,omitempty"`
	EnvironmentsNotPointed []EnvironmentNotPointed `json:"environments_not_pointed,omitempty"`

	// FailureCode names what went wrong, with FailureDetails what the server
	// printed. A cluster still waiting for its server can carry them too: the
	// server failed its checks and the same command can be run again.
	FailureCode    string `json:"failure_code,omitempty"`
	FailureDetails string `json:"failure_details,omitempty"`
	// ByCommand marks a cluster added by running a command on the server.
	ByCommand bool `json:"by_command,omitempty"`
	// CanRetry and CanNewCommand say the API would accept that action from
	// this caller now.
	CanRetry      bool `json:"can_retry,omitempty"`
	CanNewCommand bool `json:"can_new_command,omitempty"`
	// Server is what the server reported about itself.
	Server *ClusterServer `json:"server,omitempty"`
	// Install is the command to run on the server, there only while it is
	// valid and the caller may manage clusters.
	Install *ClusterInstall `json:"install,omitempty"`
}

type ClusterServer struct {
	VCPU        int    `json:"vcpu"`
	MemoryMiB   int    `json:"memory_mib"`
	DiskGiB     int    `json:"disk_gib"`
	DiskFreeGiB int    `json:"disk_free_gib"`
	System      string `json:"system"`
	Arch        string `json:"arch"`
}

type ClusterInstall struct {
	Command       string        `json:"command"`
	URL           string        `json:"url"`
	ExpiresAt     time.Time     `json:"expires_at"`
	GoShipAddress string        `json:"goship_address"`
	Ports         []InstallPort `json:"ports"`
}

// CommandWithIP is the command extended to give the server's public address,
// for a server that reaches the internet from another one. Through a pipe, sh
// takes the script's own arguments after -s --; any other wording of the
// command would turn the line into a broken one, so there is none.
func (in ClusterInstall) CommandWithIP() (string, bool) {
	piped := strings.TrimRight(in.Command, " ")
	if !strings.HasSuffix(piped, "| sudo sh") {
		return "", false
	}
	return piped + " -s -- --ip <address>", true
}

// InstallPort is a port the server's firewall must open; From is GoShip's
// address, or "anywhere".
type InstallPort struct {
	Port    int    `json:"port"`
	From    string `json:"from"`
	Purpose string `json:"purpose"`
}

// EnvironmentNotPointed is an environment a new cluster could not take, and why.
type EnvironmentNotPointed struct {
	Environment string `json:"environment"`
	Error       string `json:"error"`
}

type CreateClusterRequest struct {
	Name           string `json:"name"`
	Type           string `json:"type,omitempty"`
	Host           string `json:"host,omitempty"`
	Port           int    `json:"port,omitempty"`
	SSHUser        string `json:"ssh_user,omitempty"`
	SSHKey         string `json:"ssh_key,omitempty"`
	CloudAccountID string `json:"cloud_account_id,omitempty"`
	Region         string `json:"region,omitempty"`
	Size           string `json:"size,omitempty"`
	// Kubeconfig connects a Kubernetes cluster you already run (Type
	// "kubernetes").
	Kubeconfig string `json:"kubeconfig,omitempty"`
	// Environments are slugs of existing environments that will run on the
	// cluster once it is active. Left out, the API points every environment
	// with no working cluster.
	Environments []string `json:"environments,omitempty"`
	// Server asks for a command to run on a server you already have, instead
	// of an address and a key.
	Server bool `json:"server,omitempty"`
	// Kind "kubernetes" asks for a Kubernetes cluster the cloud provider runs
	// in the account, with Nodes nodes; MaxNodes above Nodes lets it scale up
	// to that many, 0 is a fixed pool.
	Kind     string `json:"kind,omitempty"`
	Nodes    int    `json:"nodes,omitempty"`
	MaxNodes int    `json:"max_nodes,omitempty"`
}

func (c *Client) Clusters(ctx context.Context, org string) ([]Cluster, error) {
	var clusters []Cluster
	return clusters, c.get(ctx, clustersPath(org, ""), &clusters)
}

func (c *Client) Cluster(ctx context.Context, org, id string) (*Cluster, error) {
	var cl Cluster
	return &cl, c.get(ctx, clustersPath(org, "/"+esc(id)), &cl)
}

func (c *Client) CreateCluster(ctx context.Context, org string, req CreateClusterRequest) (*Cluster, error) {
	var cl Cluster
	return &cl, c.post(ctx, clustersPath(org, ""), req, &cl)
}

// RetryCluster continues a failed installation from the stage that failed.
func (c *Client) RetryCluster(ctx context.Context, org, id string) (*Cluster, error) {
	var cl Cluster
	return &cl, c.post(ctx, clustersPath(org, "/"+esc(id)+"/retry"), nil, &cl)
}

// NewClusterCommand issues a new command to run on the cluster's server; the
// previous one stops working.
func (c *Client) NewClusterCommand(ctx context.Context, org, id string) (*Cluster, error) {
	var cl Cluster
	return &cl, c.post(ctx, clustersPath(org, "/"+esc(id)+"/command"), nil, &cl)
}

func (c *Client) DeleteCluster(ctx context.Context, org, id string, destroyServer bool) error {
	return c.delete(ctx, clustersPath(org, "/"+esc(id)), map[string]any{"destroy_server": destroyServer})
}

// ResizeOption is a size a cluster can be resized to; Current marks the one it runs on.
type ResizeOption struct {
	CloudSize
	Current bool `json:"current"`
}

func (c *Client) ClusterSizes(ctx context.Context, org, id string) ([]ResizeOption, error) {
	var sizes []ResizeOption
	return sizes, c.get(ctx, clustersPath(org, "/"+esc(id)+"/sizes"), &sizes)
}

// ScaleClusterRequest changes a managed cluster's node pool: only the fields
// given change. MaxNodes 0 turns scaling off, so it is a pointer.
type ScaleClusterRequest struct {
	Nodes    *int   `json:"nodes,omitempty"`
	MaxNodes *int   `json:"max_nodes,omitempty"`
	Size     string `json:"size,omitempty"`
}

func (c *Client) ScaleCluster(ctx context.Context, org, id string, req ScaleClusterRequest) (*Cluster, error) {
	var cl Cluster
	return &cl, c.post(ctx, clustersPath(org, "/"+esc(id)+"/scale"), req, &cl)
}

func (c *Client) ResizeCluster(ctx context.Context, org, id, size string) (*Cluster, error) {
	var cl Cluster
	return &cl, c.post(ctx, clustersPath(org, "/"+esc(id)+"/resize"), map[string]string{"size": size}, &cl)
}

// ClusterBand is one band of what GoShip charges for an organization's own
// cluster: a total of up to MaxVCPU vCPUs, 0 for no ceiling. The list holds
// active bands only.
type ClusterBand struct {
	Slug        string `json:"slug"`
	DisplayName string `json:"display_name"`
	MaxVCPU     int    `json:"max_vcpu"`
	PriceCents  int    `json:"price_cents"`
	Currency    string `json:"currency"`
}

// ClusterBands is the public band catalogue.
func (c *Client) ClusterBands(ctx context.Context) ([]ClusterBand, error) {
	var bands []ClusterBand
	return bands, c.get(ctx, "/cluster-bands", &bands)
}
