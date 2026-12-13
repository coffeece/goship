package portal

import (
	"context"
	"time"
)

// ServicePostgres is the only managed service GoShip offers, which is why the
// CLI exposes it as `goship db` rather than a generic service surface.
const ServicePostgres = "postgresql"

// Database is a database as a listing shows it. It has no place for
// credentials: those come with the read of one database, DatabaseDetail.
type Database struct {
	ID          string    `json:"id"`
	Name        string    `json:"name" table:"NAME"`
	Team        string    `json:"team"`
	Plan        string    `json:"plan" table:"PLAN"`
	Description string    `json:"description"`
	DBName      string    `json:"db_name" table:"DATABASE"`
	Status      string    `json:"status" table:"STATUS"`
	Placement   string    `json:"placement" table:"PLACEMENT"`
	ServerID    string    `json:"server_id,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	// BillingStartsAt is when billing starts for a database an invited trial
	// holds unbilled; absent otherwise.
	BillingStartsAt *time.Time `json:"billing_starts_at,omitempty"`
}

// DatabaseDetail is one database with the master user and password to
// connect to it. The API sends them to whoever may develop in the project,
// and leaves them out for a viewer.
type DatabaseDetail struct {
	Database
	DBUser     string `json:"db_user,omitempty"`
	DBPassword string `json:"db_password,omitempty"`
}

type DatabaseStats struct {
	SizeBytes   int64  `json:"size_bytes"`
	SizeMB      string `json:"size_mb" table:"SIZE (MB)"`
	Connections int    `json:"connections" table:"CONNS"`
	MaxSizeMB   int    `json:"max_size_mb" table:"MAX (MB)"`
	MaxConns    int    `json:"max_connections" table:"MAX CONNS"`

	// On a database on your own server MaxConns is the server's, MaxSizeMB 0
	// means no size limit and ServerConnections counts the whole server
	// (absent when 0).
	ServerConnections int `json:"server_connections,omitempty"`
}

type DatabaseUser struct {
	ID         string     `json:"id"`
	Username   string     `json:"username" table:"USERNAME"`
	AccessMode string     `json:"access_mode" table:"ACCESS"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
}

func (c *Client) Databases(ctx context.Context, org, project, env string) ([]Database, error) {
	var dbs []Database
	return dbs, c.get(ctx, envPath(org, project, env, "/databases"), &dbs)
}

func (c *Client) Database(ctx context.Context, org, project, env, name string) (*DatabaseDetail, error) {
	var db DatabaseDetail
	return &db, c.get(ctx, dbPath(org, project, env, name), &db)
}

func (c *Client) DatabaseStats(ctx context.Context, org, project, env, name string) (*DatabaseStats, error) {
	var stats DatabaseStats
	return &stats, c.get(ctx, dbPath(org, project, env, name)+"/stats", &stats)
}

func (c *Client) DatabaseUsers(ctx context.Context, org, project, env, name string) ([]DatabaseUser, error) {
	var users []DatabaseUser
	return users, c.get(ctx, dbPath(org, project, env, name)+"/users", &users)
}

// NewDatabaseUser is a user just created. Password is the only copy of the
// plaintext password there will ever be.
type NewDatabaseUser struct {
	User     DatabaseUser `json:"user"`
	Password string       `json:"password"`
}

func (c *Client) CreateDatabaseUser(ctx context.Context, org, project, env, name, username, accessMode string) (*NewDatabaseUser, error) {
	var out NewDatabaseUser
	body := map[string]string{"username": username}
	if accessMode != "" {
		body["access_mode"] = accessMode
	}
	return &out, c.post(ctx, dbPath(org, project, env, name)+"/users", body, &out)
}

// DatabaseExtension is one extension of a database. Status is "enabled",
// "enabling" (the server is still installing it) or "available" (it can be
// enabled) when it comes from DatabaseExtensions.Rows.
type DatabaseExtension struct {
	Name    string `json:"name" table:"NAME"`
	Version string `json:"version,omitempty" table:"VERSION"`
	Status  string `json:"status,omitempty" table:"STATUS"`
}

type AvailableExtension struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Comment string `json:"comment"`
}

type DatabaseExtensions struct {
	Enabled   []DatabaseExtension  `json:"enabled"`
	Available []AvailableExtension `json:"available"`
	Pending   []string             `json:"pending"`
}

// Rows flattens the three lists into one table: enabled, then enabling,
// then available.
func (e *DatabaseExtensions) Rows() []DatabaseExtension {
	rows := make([]DatabaseExtension, 0, len(e.Enabled)+len(e.Pending)+len(e.Available))
	for _, x := range e.Enabled {
		rows = append(rows, DatabaseExtension{Name: x.Name, Version: x.Version, Status: "enabled"})
	}
	for _, n := range e.Pending {
		rows = append(rows, DatabaseExtension{Name: n, Status: "enabling"})
	}
	for _, a := range e.Available {
		rows = append(rows, DatabaseExtension{Name: a.Name, Version: a.Version, Status: "available"})
	}
	return rows
}

// IsEnabled reports whether name is in the enabled list.
func (e *DatabaseExtensions) IsEnabled(name string) (DatabaseExtension, bool) {
	for _, x := range e.Enabled {
		if x.Name == name {
			return x, true
		}
	}
	return DatabaseExtension{}, false
}

func (c *Client) DatabaseExtensions(ctx context.Context, org, project, env, name string) (*DatabaseExtensions, error) {
	var exts DatabaseExtensions
	return &exts, c.get(ctx, dbPath(org, project, env, name)+"/extensions", &exts)
}

// EnableDatabaseExtension returns Status "enabled", or "enabling" when the
// server lets a slow install finish in the background; poll
// DatabaseExtensions until the name shows as enabled.
func (c *Client) EnableDatabaseExtension(ctx context.Context, org, project, env, name, ext string) (*DatabaseExtension, error) {
	var out DatabaseExtension
	return &out, c.post(ctx, dbPath(org, project, env, name)+"/extensions", map[string]string{"name": ext}, &out)
}

func (c *Client) DisableDatabaseExtension(ctx context.Context, org, project, env, name, ext string) error {
	return c.delete(ctx, dbPath(org, project, env, name)+"/extensions/"+esc(ext), nil)
}

// CreateDatabase leaves the plan out when it is empty, which is how a database
// on your own server is created. sizeLimitMB nil means no limit.
func (c *Client) CreateDatabase(ctx context.Context, org, project, env, name, plan, description, serverID string, sizeLimitMB *int) (Change, error) {
	body := map[string]any{"name": name, "description": description}
	if plan != "" {
		body["plan"] = plan
	}
	if serverID != "" {
		body["server_id"] = serverID
	}
	if sizeLimitMB != nil {
		body["size_limit_mb"] = *sizeLimitMB
	}
	var out Change
	err := c.post(ctx, instancesPath(org, project, env), body, &out)
	return out, madeChange(err)
}

// SetDatabaseSizeLimit sets the size limit of a database on your own server;
// nil clears it. The limit is enforced by a periodic check, not immediately.
func (c *Client) SetDatabaseSizeLimit(ctx context.Context, org, project, env, name string, mb *int) (string, error) {
	var out struct {
		Message string `json:"message"`
	}
	err := c.put(ctx, dbPath(org, project, env, name)+"/size-limit", map[string]*int{"size_limit_mb": mb}, &out)
	return out.Message, err
}

func (c *Client) DeleteDatabase(ctx context.Context, org, project, env, name string) error {
	return c.delete(ctx, instancesPath(org, project, env)+"/"+esc(name), nil)
}

func (c *Client) BindDatabase(ctx context.Context, org, project, env, name, appName string) error {
	return c.post(ctx, instancesPath(org, project, env)+"/"+esc(name)+"/bind", map[string]string{"app_name": appName}, nil)
}

func (c *Client) UnbindDatabase(ctx context.Context, org, project, env, name, appName string) error {
	return c.delete(ctx, instancesPath(org, project, env)+"/"+esc(name)+"/bind/"+esc(appName), nil)
}

func dbPath(org, project, env, name string) string {
	return envPath(org, project, env, "/databases/"+esc(name))
}

func instancesPath(org, project, env string) string {
	return envPath(org, project, env, "/services/"+ServicePostgres+"/instances")
}
