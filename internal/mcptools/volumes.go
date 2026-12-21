package mcptools

import (
	"context"

	"github.com/coffeece/goship/internal/deploy"
	"github.com/coffeece/goship/internal/portal"
)

type VolumeList struct {
	Volumes []portal.Volume `json:"volumes"`
}

type VolumeArg struct {
	ProjectArg
	Volume string `json:"volume" jsonschema:"volume name"`
}

type CreateVolumeArgs struct {
	ProjectArg
	Name        string `json:"name"`
	Plan        string `json:"plan" jsonschema:"byon-local (the disk of a server or cloud machine of the customer's), do-block-storage (a DigitalOcean machine with block storage) or gcp-disk (a Kubernetes cluster run by Google Cloud); a plan the cluster does not offer is refused with the plans it offers"`
	CapacityGiB int    `json:"capacity_gib" jsonschema:"size in GiB"`
}

type VolumeBindArgs struct {
	VolumeArg
	App        string `json:"app"`
	MountPoint string `json:"mount_point" jsonschema:"absolute path inside the app, e.g. /data"`
	ReadOnly   bool   `json:"read_only,omitempty"`
}

func (r *registry) volumes() {
	tool(r, "goship_list_volumes", "List the persistent disks in the environment, the cluster each is on and what they are mounted in.", read,
		func(ctx context.Context, c *portal.Client, t deploy.Target, _ ProjectArg) (VolumeList, error) {
			v, err := c.Volumes(ctx, t.Org, t.Project, t.Environment)
			return VolumeList{Volumes: v}, err
		})
	tool(r, "goship_get_volume", "Show one volume.", read,
		func(ctx context.Context, c *portal.Client, t deploy.Target, in VolumeArg) (*portal.Volume, error) {
			return c.Volume(ctx, t.Org, t.Project, t.Environment, in.Volume)
		})
	tool(r, "goship_create_volume", "Create a persistent disk on the cluster the environment runs on, which must be one of the organization's own: GoShip's shared cluster has no volumes.", write,
		func(ctx context.Context, c *portal.Client, t deploy.Target, in CreateVolumeArgs) (*portal.Volume, error) {
			return c.CreateVolume(ctx, t.Org, t.Project, t.Environment, in.Name, in.Plan, in.CapacityGiB)
		})
	tool(r, "goship_bind_volume", "Mount a volume in an app at a path. The app restarts.", write,
		func(ctx context.Context, c *portal.Client, t deploy.Target, in VolumeBindArgs) (Message, error) {
			if err := c.BindVolume(ctx, t.Org, t.Project, t.Environment, in.Volume, in.App, in.MountPoint, in.ReadOnly); err != nil {
				return Message{}, err
			}
			return msgf("Volume %s mounted in %s at %s.", in.Volume, in.App, in.MountPoint)
		})
	tool(r, "goship_unbind_volume", "Unmount a volume from an app. The data stays on the disk.", write,
		func(ctx context.Context, c *portal.Client, t deploy.Target, in VolumeBindArgs) (Message, error) {
			if err := c.UnbindVolume(ctx, t.Org, t.Project, t.Environment, in.Volume, in.App, in.MountPoint); err != nil {
				return Message{}, err
			}
			return msgf("Volume %s unmounted from %s.", in.Volume, in.App)
		})
	tool(r, "goship_delete_volume", "Delete a volume and the data on it.", destructive,
		func(ctx context.Context, c *portal.Client, t deploy.Target, in VolumeArg) (Message, error) {
			if err := c.DeleteVolume(ctx, t.Org, t.Project, t.Environment, in.Volume); err != nil {
				return Message{}, err
			}
			return msgf("Volume %s deleted from %s.", in.Volume, t)
		})
}
