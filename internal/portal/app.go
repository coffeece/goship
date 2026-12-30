package portal

import (
	"context"
	"time"
)

type App struct {
	ID        string `json:"id"`
	Name      string `json:"name" table:"NAME"`
	TsuruName string `json:"tsuru_name"`
	OrgID     string `json:"org_id"`
	// No table tag: Tsuru's list endpoint omits the platform, so a column for
	// it would be empty on `goship apps`, the command that shows it most. It is
	// still in the JSON, and `app info` fills it.
	Platform    string    `json:"platform"`
	Pool        string    `json:"pool,omitempty"`
	PlanSlug    string    `json:"plan_slug"`
	PlanName    string    `json:"plan_name" table:"PLAN"`
	Description string    `json:"description,omitempty"`
	Tags        []string  `json:"tags,omitempty"`
	TeamOwner   string    `json:"team_owner,omitempty"`
	Status      string    `json:"status" table:"STATUS"`
	Visibility  string    `json:"visibility" table:"VISIBILITY"`
	Units       []AppUnit `json:"units"`
	Addresses   []string  `json:"addresses,omitempty" table:"ADDRESS"`
	CNames      []string  `json:"cnames,omitempty"`
	Deploys     uint      `json:"deploys"`
	IP          string    `json:"ip,omitempty"`
	Error       string    `json:"error,omitempty"`
	Paused      bool      `json:"paused,omitempty"`
	IdleWarned  bool      `json:"idle_warned,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	// Environment is the slug of the environment the app lives in, Cluster
	// the cluster that environment runs it on for this project.
	Environment string     `json:"environment"`
	Cluster     ClusterRef `json:"cluster"`
	// Latest probe from outside, nil until one ran: that the login page
	// fronts a private app, or that an internal app's old address is gone.
	AccessCheck *AccessCheck `json:"access_check,omitempty"`
	// BillingStartsAt is when billing starts for an app an invited trial holds
	// unbilled; absent otherwise.
	BillingStartsAt *time.Time `json:"billing_starts_at,omitempty"`
}

// AccessCheckLoginCheckUnreachable is the AccessCheck.Reason set when the
// app's host answered 5xx: the node cannot reach GoShip's login check.
const AccessCheckLoginCheckUnreachable = "login_check_unreachable"

type AccessCheck struct {
	CheckedAt time.Time `json:"checked_at"`
	OK        bool      `json:"ok"`
	Host      string    `json:"host,omitempty"`
	Reason    string    `json:"reason,omitempty"`
}

type AppUnit struct {
	ID          string `json:"id" table:"ID"`
	Status      string `json:"status" table:"STATUS"`
	ProcessName string `json:"process_name" table:"PROCESS"`
	Address     string `json:"address,omitempty" table:"ADDRESS"`
}

type CreateAppRequest struct {
	Name        string `json:"name"`
	Platform    string `json:"platform"`
	Plan        string `json:"plan,omitempty"`
	Description string `json:"description,omitempty"`
	Private     bool   `json:"private,omitempty"`
	// Internal creates the app with no public address.
	Internal bool `json:"internal,omitempty"`
	// NoDomain attaches no custom domain at all, even when the project or
	// organization has a default.
	NoDomain bool `json:"no_domain,omitempty"`
}

func (c *Client) Apps(ctx context.Context, org, project, env string) ([]App, error) {
	var apps []App
	return apps, c.get(ctx, envPath(org, project, env, "/apps"), &apps)
}

func (c *Client) App(ctx context.Context, org, project, env, name string) (*App, error) {
	var app App
	return &app, c.get(ctx, appPath(org, project, env, name), &app)
}

func (c *Client) CreateApp(ctx context.Context, org, project, env string, req CreateAppRequest) (*App, error) {
	var app App
	return &app, c.post(ctx, envPath(org, project, env, "/apps"), req, &app)
}

func (c *Client) DeleteApp(ctx context.Context, org, project, env, name string) error {
	return c.delete(ctx, appPath(org, project, env, name), nil)
}

// Lifecycle runs one of start, stop, restart or wake.
func (c *Client) Lifecycle(ctx context.Context, org, project, env, name, action string) error {
	return c.post(ctx, appPath(org, project, env, name)+"/"+action, nil, nil)
}

func (c *Client) ScaleApp(ctx context.Context, org, project, env, name string, units int) error {
	return c.put(ctx, appPath(org, project, env, name)+"/units", map[string]int{"units": units}, nil)
}

func (c *Client) SetAppPlan(ctx context.Context, org, project, env, name, plan string) (Change, error) {
	var out Change
	err := c.put(ctx, appPath(org, project, env, name)+"/plan", map[string]string{"plan": plan}, &out)
	return out, madeChange(err)
}

type EnvVar struct {
	Name   string `json:"name" table:"NAME"`
	Value  string `json:"value" table:"VALUE"`
	Public bool   `json:"public" table:"PUBLIC"`
}

func (c *Client) Env(ctx context.Context, org, project, env, name string) ([]EnvVar, error) {
	var envs []EnvVar
	return envs, c.get(ctx, appPath(org, project, env, name)+"/env", &envs)
}

func (c *Client) SetEnv(ctx context.Context, org, project, env, name string, envs []EnvVar, noRestart bool) error {
	body := struct {
		Envs      []EnvVar `json:"envs"`
		NoRestart bool     `json:"no_restart"`
	}{envs, noRestart}
	return c.post(ctx, appPath(org, project, env, name)+"/env", body, nil)
}

func (c *Client) UnsetEnv(ctx context.Context, org, project, env, name string, keys []string, noRestart bool) error {
	body := struct {
		Envs      []string `json:"envs"`
		NoRestart bool     `json:"no_restart"`
	}{keys, noRestart}
	return c.delete(ctx, appPath(org, project, env, name)+"/env", body)
}
