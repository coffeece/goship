package mcptools

import (
	"context"
	"fmt"

	"github.com/coffeece/goship/internal/deploy"
	"github.com/coffeece/goship/internal/portal"
)

type AppArg struct {
	ProjectArg
	App string `json:"app" jsonschema:"app name"`
}

type AppList struct {
	Apps []portal.App `json:"apps"`
}

type CreateAppArgs struct {
	ProjectArg
	Name     string `json:"name" jsonschema:"app name: lowercase letters, digits and hyphens"`
	Platform string `json:"platform,omitempty" jsonschema:"go, python, nodejs or static; omit for an app built from a Dockerfile"`
	Plan     string `json:"plan,omitempty" jsonschema:"plan slug from goship_list_plans; omitted, a free plan of the environment is picked when there is one"`
	Private  bool   `json:"private,omitempty" jsonschema:"true puts a GoShip login page in front of the app from its first deploy"`
	Internal bool   `json:"internal,omitempty" jsonschema:"true gives the app no public address: a worker, or a service only the user's other apps call. Not with private"`
	NoDomain bool   `json:"no_domain,omitempty" jsonschema:"attach no custom domain, even when the project or organization has a default"`
}

type ScaleArgs struct {
	AppArg
	Units int `json:"units" jsonschema:"number of units to run"`
}

type SetPlanArgs struct {
	AppArg
	Plan string `json:"plan" jsonschema:"plan slug from goship_list_plans"`
}

func (r *registry) apps() {
	tool(r, "goship_list_apps", "List the apps of a project in one environment, with status, plan and address.", read,
		func(ctx context.Context, c *portal.Client, t deploy.Target, _ ProjectArg) (AppList, error) {
			apps, err := c.Apps(ctx, t.Org, t.Project, t.Environment)
			return AppList{Apps: apps}, err
		})
	tool(r, "goship_get_app", "Show one app: platform, plan, units, addresses, custom domains and last error. An app with deploys 0 already has its address, which starts answering at the first deploy.", read,
		func(ctx context.Context, c *portal.Client, t deploy.Target, in AppArg) (*portal.App, error) {
			return c.App(ctx, t.Org, t.Project, t.Environment, in.App)
		})
	tool(r, "goship_create_app", "Create an app without deploying it. goship_deploy creates the app itself when it is missing, so this is only for creating ahead of a deploy. addresses is where the app will answer, known now and live from its first deploy: use it for what must be configured beforehand (a callback URL, a webhook, an env var); an internal app has none. billing_starts_at is set while an invited trial holds the app unbilled: tell the user that date.", write,
		func(ctx context.Context, c *portal.Client, t deploy.Target, in CreateAppArgs) (*portal.App, error) {
			req := portal.CreateAppRequest{Name: in.Name, Platform: in.Platform, Plan: in.Plan, Private: in.Private, Internal: in.Internal, NoDomain: in.NoDomain}
			if in.Plan == "" {
				chosen, err := deploy.ChoosePlan(ctx, c, t)
				if err != nil {
					return nil, err
				}
				req.Plan = chosen.Slug
			}
			return c.CreateApp(ctx, t.Org, t.Project, t.Environment, req)
		})
	tool(r, "goship_delete_app", "Delete an app, its releases and its routes.", destructive,
		func(ctx context.Context, c *portal.Client, t deploy.Target, in AppArg) (Message, error) {
			if err := c.DeleteApp(ctx, t.Org, t.Project, t.Environment, in.App); err != nil {
				return Message{}, err
			}
			return msgf("App %s deleted from %s.", in.App, t)
		})
	for _, action := range []string{"start", "stop", "restart"} {
		tool(r, "goship_"+action+"_app", fmt.Sprintf("%s an app's units.", capitalize(action)), write,
			func(ctx context.Context, c *portal.Client, t deploy.Target, in AppArg) (Message, error) {
				if err := c.Lifecycle(ctx, t.Org, t.Project, t.Environment, in.App, action); err != nil {
					return Message{}, err
				}
				return msgf("App %s: %s requested.", in.App, action)
			})
	}
	tool(r, "goship_scale_app", "Set how many units of an app run.", write,
		func(ctx context.Context, c *portal.Client, t deploy.Target, in ScaleArgs) (Message, error) {
			if err := c.ScaleApp(ctx, t.Org, t.Project, t.Environment, in.App, in.Units); err != nil {
				return Message{}, err
			}
			return msgf("App %s scaled to %d unit(s).", in.App, in.Units)
		})
	tool(r, "goship_set_app_plan", "Change an app's plan (CPU, memory and price). Takes effect on the next release. billing_starts_at is set while an invited trial holds the app unbilled: tell the user that date.", write,
		func(ctx context.Context, c *portal.Client, t deploy.Target, in SetPlanArgs) (BilledMessage, error) {
			ch, err := c.SetAppPlan(ctx, t.Org, t.Project, t.Environment, in.App, in.Plan)
			if err != nil {
				return BilledMessage{}, err
			}
			return billedf(ch, "App %s moved to plan %s.", in.App, in.Plan)
		})
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return string(s[0]-'a'+'A') + s[1:]
}
