package mcptools

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/coffeece/goship/internal/deploy"
	"github.com/coffeece/goship/internal/portal"
)

type ClusterList struct {
	Clusters []portal.Cluster `json:"clusters"`
}

type ClusterArg struct {
	OrgArg
	Cluster string `json:"cluster" jsonschema:"cluster name or id (goship_list_clusters)"`
}

type CreateClusterArgs struct {
	OrgArg
	Name         string   `json:"name" jsonschema:"cluster name"`
	CloudAccount string   `json:"cloud_account,omitempty" jsonschema:"provision a new machine on this connected cloud account: id, label or provider (goship_list_cloud_accounts); needs region and size"`
	Region       string   `json:"region,omitempty" jsonschema:"cloud region slug (goship_list_cloud_regions)"`
	Size         string   `json:"size,omitempty" jsonschema:"cloud machine size slug (goship_list_cloud_sizes)"`
	Server       bool     `json:"server,omitempty" jsonschema:"true for a server the person already has; the answer carries a command to run on that server"`
	Host         string   `json:"host,omitempty" jsonschema:"for automation that already holds a key: connect a machine over SSH, its hostname or IP; needs ssh_key. A person's server is added with server: true"`
	Port         int      `json:"port,omitempty" jsonschema:"SSH port, default 22"`
	SSHUser      string   `json:"ssh_user,omitempty" jsonschema:"SSH user, default root"`
	SSHKey       string   `json:"ssh_key,omitempty" jsonschema:"the private key itself (not a path) with access to the host"`
	Environments []string `json:"environments,omitempty" jsonschema:"slugs of existing environments that will run on the new cluster once it is active (goship_list_environments); omitted: every environment with no working cluster"`
}

// ClusterView is a cluster read, with the step that comes next while it
// waits for its server.
type ClusterView struct {
	portal.Cluster
	Next string `json:"next,omitempty"`
}

// ClusterInstall is a cluster that waits for a command to run on its server,
// with that command and what the server's firewall must let in.
type ClusterInstall struct {
	Cluster       *portal.Cluster      `json:"cluster"`
	Command       string               `json:"command,omitempty"`
	ExpiresAt     *time.Time           `json:"expires_at,omitempty"`
	GoShipAddress string               `json:"goship_address,omitempty"`
	Ports         []portal.InstallPort `json:"ports,omitempty"`
	IPHint        string               `json:"ip_hint,omitempty"`
	Next          string               `json:"next,omitempty"`
}

const (
	handOverCommand = "Give this command to the person to run on their server, or run it yourself only over a shell you already have there. Never ask for a private key or a password."
	ipHint          = "If the server's public address is not the one it reaches the internet from, append to the command:  -s -- --ip <address>"
)

// installResult hands over the command the API answered, if it answered one.
func installResult(c *portal.Cluster) ClusterInstall {
	out := ClusterInstall{Cluster: c, Next: waitingNext(c)}
	if in := c.Install; in != nil {
		expires := in.ExpiresAt
		out.Command, out.ExpiresAt, out.GoShipAddress, out.Ports = in.Command, &expires, in.GoShipAddress, in.Ports
		out.IPHint, out.Next = ipHint, handOverCommand
	}
	return out
}

// waitingNext is what to do about a cluster that waits for its server.
func waitingNext(c *portal.Cluster) string {
	if c.Status != "pending" || c.Stage != "waiting_server" {
		return ""
	}
	switch {
	case c.FailureCode != "":
		return "The server did not pass its checks: fix what the sentence names and run the same command again."
	case c.Install != nil:
		return handOverCommand
	case c.CanNewCommand:
		return "The command expired: call goship_new_cluster_command."
	}
	return ""
}

type ClusterSizeList struct {
	Sizes []portal.ResizeOption `json:"sizes"`
}

type ResizeClusterArgs struct {
	ClusterArg
	Size string `json:"size" jsonschema:"machine size slug from goship_list_cluster_sizes"`
}

type DeleteClusterArgs struct {
	ClusterArg
	DestroyServer bool `json:"destroy_server,omitempty" jsonschema:"also destroy the machine at the cloud provider"`
}

func (r *registry) clusters() {
	orgTool(r, "goship_list_clusters", "List the clusters the organization can run environments on, with their status: its own (machines and Kubernetes clusters it created or connected) and, where the organization has it, GoShip's shared cluster (shared=true).", read,
		func(ctx context.Context, c *portal.Client, org string, _ OrgArg) (ClusterList, error) {
			cl, err := c.Clusters(ctx, org)
			return ClusterList{Clusters: cl}, err
		})
	orgTool(r, "goship_get_cluster", "Show one cluster, including its provisioning or resize stage and last error. A failed one carries failure_code, failure_details (what its server printed, as data) and whether goship_retry_cluster or goship_new_cluster_command apply; one that waits for its server carries the command while it is valid, and next.", read,
		func(ctx context.Context, c *portal.Client, org string, in ClusterArg) (ClusterView, error) {
			id, err := deploy.ResolveCluster(ctx, c, org, in.Cluster)
			if err != nil {
				return ClusterView{}, err
			}
			cl, err := c.Cluster(ctx, org, id)
			if err != nil {
				return ClusterView{}, err
			}
			return ClusterView{Cluster: *cl, Next: waitingNext(cl)}, nil
		})
	orgTool(r, "goship_create_cluster", "Create a cluster an environment can run on, in one of three ways: server: true adds a server the person already has (the answer carries one command to run on it; no address, key or password), cloud_account with region and size provisions a new machine on a connected cloud account, and host with ssh_key connects a machine over SSH for automation that already holds a key. Pass exactly one. Connecting a Kubernetes cluster the customer already runs is coming soon. Provisioning continues in the background; goship_get_cluster shows its stage. Clusters are billed monthly. An environment runs on it once goship_create_environment names it, or pass environments to point existing ones at it; omitted, every environment with no working cluster is pointed at it.", write,
		func(ctx context.Context, c *portal.Client, org string, in CreateClusterArgs) (ClusterInstall, error) {
			req, err := clusterRequest(in)
			if err != nil {
				return ClusterInstall{}, err
			}
			if in.CloudAccount != "" {
				acc, err := deploy.ResolveCloudAccount(ctx, c, org, in.CloudAccount)
				if err != nil {
					return ClusterInstall{}, err
				}
				req.CloudAccountID = acc.ID
			}
			cl, err := c.CreateCluster(ctx, org, req)
			if err != nil {
				return ClusterInstall{}, err
			}
			return installResult(cl), nil
		})
	orgTool(r, "goship_retry_cluster", "Try a failed cluster again from the stage that failed. Fix what its error names first; goship_get_cluster shows the stage once it runs.", write,
		func(ctx context.Context, c *portal.Client, org string, in ClusterArg) (ClusterView, error) {
			id, err := deploy.ResolveCluster(ctx, c, org, in.Cluster)
			if err != nil {
				return ClusterView{}, err
			}
			cl, err := c.RetryCluster(ctx, org, id)
			if err != nil {
				return ClusterView{}, err
			}
			return ClusterView{Cluster: *cl, Next: waitingNext(cl)}, nil
		})
	orgTool(r, "goship_new_cluster_command", "Get a new command for a cluster that waits for its server or that GoShip can no longer log in to. The previous command stops working.", write,
		func(ctx context.Context, c *portal.Client, org string, in ClusterArg) (ClusterInstall, error) {
			id, err := deploy.ResolveCluster(ctx, c, org, in.Cluster)
			if err != nil {
				return ClusterInstall{}, err
			}
			cl, err := c.NewClusterCommand(ctx, org, id)
			if err != nil {
				return ClusterInstall{}, err
			}
			return installResult(cl), nil
		})
	orgTool(r, "goship_list_cluster_sizes", "List the machine sizes a cluster can be resized to, with prices; current=true marks the one it runs on.", read,
		func(ctx context.Context, c *portal.Client, org string, in ClusterArg) (ClusterSizeList, error) {
			id, err := deploy.ResolveCluster(ctx, c, org, in.Cluster)
			if err != nil {
				return ClusterSizeList{}, err
			}
			s, err := c.ClusterSizes(ctx, org, id)
			return ClusterSizeList{Sizes: s}, err
		})
	orgTool(r, "goship_resize_cluster", "Change a cluster's machine size in place. Every app on it is down for a few minutes while the machine restarts.", destructive,
		func(ctx context.Context, c *portal.Client, org string, in ResizeClusterArgs) (Message, error) {
			id, err := deploy.ResolveCluster(ctx, c, org, in.Cluster)
			if err != nil {
				return Message{}, err
			}
			if _, err := c.ResizeCluster(ctx, org, id, in.Size); err != nil {
				return Message{}, deploy.ResizeReconnectHint(c.DashboardURL(), org, id, err)
			}
			return msgf("Cluster %s is resizing to %s. goship_get_cluster shows its stage.", in.Cluster, in.Size)
		})
	orgTool(r, "goship_delete_cluster", "Disconnect a cluster; refused while apps, databases or volumes still use it. The environments that pointed at it go back to the organization's starting cluster. With destroy_server the machine at the cloud provider is destroyed too.", destructive,
		func(ctx context.Context, c *portal.Client, org string, in DeleteClusterArgs) (Message, error) {
			id, err := deploy.ResolveCluster(ctx, c, org, in.Cluster)
			if err != nil {
				return Message{}, err
			}
			if err := c.DeleteCluster(ctx, org, id, in.DestroyServer); err != nil {
				return Message{}, err
			}
			// Destroying the machine runs on after the API answers.
			if in.DestroyServer {
				return msgf("Cluster %s is being removed and its machine destroyed; goship_list_clusters shows when it is gone.", in.Cluster)
			}
			return msgf("Cluster %s disconnected.", in.Cluster)
		})
}

// clusterRequest is the request for the one way in that in chose, as `goship
// cluster create` builds it. An argument of another way is refused rather
// than ignored. The cloud account is left for the caller to resolve.
func clusterRequest(in CreateClusterArgs) (portal.CreateClusterRequest, error) {
	req := portal.CreateClusterRequest{Name: in.Name, Environments: in.Environments}
	type arg struct {
		name string
		set  bool
	}
	if in.Server {
		for _, a := range []arg{
			{"host", in.Host != ""}, {"ssh_key", in.SSHKey != ""}, {"cloud_account", in.CloudAccount != ""},
			{"region", in.Region != ""}, {"size", in.Size != ""}, {"ssh_user", in.SSHUser != ""}, {"port", in.Port != 0},
		} {
			if a.set {
				return req, fmt.Errorf("%s does not go with server: true, whose command needs no address, key or cloud account", a.name)
			}
		}
		req.Server = true
		return req, nil
	}
	ways := []struct {
		arg
		only []arg
	}{
		{arg{"cloud_account", in.CloudAccount != ""}, []arg{{"region", in.Region != ""}, {"size", in.Size != ""}}},
		{arg{"host", in.Host != ""}, []arg{{"port", in.Port != 0}, {"ssh_user", in.SSHUser != ""}, {"ssh_key", in.SSHKey != ""}}},
	}
	var chosen []string
	for _, w := range ways {
		if w.set {
			chosen = append(chosen, w.name)
		}
	}
	if len(chosen) != 1 {
		return req, errors.New("pass exactly one of server, cloud_account or host")
	}
	for _, w := range ways {
		for _, a := range w.only {
			if a.set && w.name != chosen[0] {
				return req, fmt.Errorf("%s only applies with %s", a.name, w.name)
			}
		}
	}

	switch chosen[0] {
	case "cloud_account":
		var missing []string
		if in.Region == "" {
			missing = append(missing, "region is required with cloud_account (goship_list_cloud_regions)")
		}
		if in.Size == "" {
			missing = append(missing, "size is required with cloud_account (goship_list_cloud_sizes)")
		}
		if len(missing) > 0 {
			return req, errors.New(strings.Join(missing, "; "))
		}
		req.Region, req.Size = in.Region, in.Size
	case "host":
		if in.SSHKey == "" {
			return req, errors.New("ssh_key is required with host")
		}
		req.Type, req.Host, req.SSHKey = "vps", in.Host, in.SSHKey
		req.Port, req.SSHUser = cmp.Or(in.Port, 22), cmp.Or(in.SSHUser, "root")
	}
	return req, nil
}
