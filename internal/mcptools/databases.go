package mcptools

import (
	"context"
	"errors"
	"fmt"

	"github.com/coffeece/goship/internal/deploy"
	"github.com/coffeece/goship/internal/portal"
)

type DBArg struct {
	ProjectArg
	Database string `json:"database" jsonschema:"database name"`
}

type DBList struct {
	Databases []portal.Database `json:"databases"`
}

type DBUserList struct {
	Users []portal.DatabaseUser `json:"users"`
}

type CreateDBArgs struct {
	ProjectArg
	Name        string `json:"name" jsonschema:"database name"`
	Plan        string `json:"plan,omitempty" jsonschema:"database plan slug; required on GoShip, ignored on the customer's own server"`
	Description string `json:"description,omitempty"`
	Server      string `json:"server,omitempty" jsonschema:"place it on one of the customer's own database servers, by name or id (goship_list_database_servers), or pass goship for GoShip's managed PostgreSQL; default: the environment's database server"`
	SizeLimitMB *int   `json:"size_limit_mb,omitempty" jsonschema:"size limit in MB (minimum 10), only for a database on the customer's own server; default: none"`
}

type SetDBSizeLimitArgs struct {
	DBArg
	SizeLimitMB int `json:"size_limit_mb" jsonschema:"size limit in MB (minimum 10); 0 removes the limit"`
}

type CreateDBUserArgs struct {
	DBArg
	Username   string `json:"username"`
	AccessMode string `json:"access_mode,omitempty" jsonschema:"readwrite (default) or readonly"`
}

type EnableDBExtensionArgs struct {
	DBArg
	Extension string `json:"extension" jsonschema:"extension name from the available list, e.g. postgis"`
}

type DBBindArgs struct {
	DBArg
	App string `json:"app" jsonschema:"app to bind; it gets DATABASE_URL and the PG* variables"`
}

func (r *registry) databases() {
	tool(r, "goship_list_databases", "List the managed PostgreSQL databases of a project in one environment.", read,
		func(ctx context.Context, c *portal.Client, t deploy.Target, _ ProjectArg) (DBList, error) {
			dbs, err := c.Databases(ctx, t.Org, t.Project, t.Environment)
			return DBList{Databases: dbs}, err
		})
	tool(r, "goship_get_database", "Show one database, including its connection details.", read,
		func(ctx context.Context, c *portal.Client, t deploy.Target, in DBArg) (*portal.DatabaseDetail, error) {
			return c.Database(ctx, t.Org, t.Project, t.Environment, in.Database)
		})
	tool(r, "goship_database_stats", "Show a database's size and connection count against its plan's limits.", read,
		func(ctx context.Context, c *portal.Client, t deploy.Target, in DBArg) (*portal.DatabaseStats, error) {
			return c.DatabaseStats(ctx, t.Org, t.Project, t.Environment, in.Database)
		})
	tool(r, "goship_list_database_users", "List the extra users of a database.", read,
		func(ctx context.Context, c *portal.Client, t deploy.Target, in DBArg) (DBUserList, error) {
			users, err := c.DatabaseUsers(ctx, t.Org, t.Project, t.Environment, in.Database)
			return DBUserList{Users: users}, err
		})
	tool(r, "goship_create_database_user", "Create a database user. The password is returned once, here only.", write,
		func(ctx context.Context, c *portal.Client, t deploy.Target, in CreateDBUserArgs) (*portal.NewDatabaseUser, error) {
			return c.CreateDatabaseUser(ctx, t.Org, t.Project, t.Environment, in.Database, in.Username, in.AccessMode)
		})
	tool(r, "goship_list_database_extensions", "List a database's PostgreSQL extensions: enabled, still enabling, and available to enable.", read,
		func(ctx context.Context, c *portal.Client, t deploy.Target, in DBArg) (*portal.DatabaseExtensions, error) {
			return c.DatabaseExtensions(ctx, t.Org, t.Project, t.Environment, in.Database)
		})
	tool(r, "goship_enable_database_extension", "Enable a PostgreSQL extension (postgis, pg_trgm, citext, ...) on a database. Status enabling means the server is still installing it; list the extensions again until it shows as enabled.", write,
		func(ctx context.Context, c *portal.Client, t deploy.Target, in EnableDBExtensionArgs) (*portal.DatabaseExtension, error) {
			return c.EnableDatabaseExtension(ctx, t.Org, t.Project, t.Environment, in.Database, in.Extension)
		})
	tool(r, "goship_disable_database_extension", "Disable a PostgreSQL extension on a database; refused while tables still use it. vector (pgvector) is always on.", write,
		func(ctx context.Context, c *portal.Client, t deploy.Target, in EnableDBExtensionArgs) (Message, error) {
			if err := c.DisableDatabaseExtension(ctx, t.Org, t.Project, t.Environment, in.Database, in.Extension); err != nil {
				return Message{}, err
			}
			return msgf("Extension %s disabled on %s.", in.Extension, in.Database)
		})
	tool(r, "goship_create_database", "Create a managed PostgreSQL database. On GoShip's server (server goship, or no server when the environment uses it) a plan is required and billed. On one of the customer's own database servers (server) there is no plan and GoShip bills nothing: the server's disk and connections are the limits, and an optional size_limit_mb caps this database. A server still provisioning queues the database until it is ready (status pending, then ready). billing_starts_at is set while an invited trial holds the database unbilled: tell the user that date.", write,
		func(ctx context.Context, c *portal.Client, t deploy.Target, in CreateDBArgs) (BilledMessage, error) {
			// No server is the environment's database server, which may be
			// one of the customer's own: then there is no plan either.
			// With a plan and no server the API places it, and ignores the plan
			// on a server of the customer's.
			var srv *portal.DatabaseServer
			var fromEnv bool
			if in.Server != "" || in.Plan == "" {
				var err error
				if srv, fromEnv, err = deploy.DatabasePlacement(ctx, c, t, in.Server); err != nil {
					return BilledMessage{}, err
				}
			}
			onGoShip := srv == nil
			if onGoShip && in.Plan == "" {
				return BilledMessage{}, errors.New("plan is required: the database goes on GoShip's PostgreSQL (pass server to use one of the customer's own)")
			}
			if onGoShip && in.SizeLimitMB != nil {
				return BilledMessage{}, errors.New("size_limit_mb is only for databases on the customer's own server")
			}
			if in.SizeLimitMB != nil {
				if err := checkSizeLimitMB(*in.SizeLimitMB); err != nil {
					return BilledMessage{}, err
				}
			}
			var serverID, plan string
			switch {
			case in.Server == deploy.GoShipDatabaseServer:
				serverID, plan = in.Server, in.Plan
			case srv == nil:
				plan = in.Plan
			case !fromEnv:
				serverID = srv.ID
			}
			ch, err := c.CreateDatabase(ctx, t.Org, t.Project, t.Environment, in.Name, plan, in.Description, serverID, in.SizeLimitMB)
			if err != nil {
				return BilledMessage{}, err
			}
			if !onGoShip {
				return billedf(ch, "Database %s is being created on server %s; it is queued while the server is still provisioning.", in.Name, srv.Name)
			}
			return billedf(ch, "Database %s is being created.", in.Name)
		})
	tool(r, "goship_set_database_size_limit", "Set or remove the size limit of a database on the customer's own server (0 removes it). A periodic check enforces it, so it applies within minutes, not instantly. Databases on GoShip's server are limited by their plan instead.", write,
		func(ctx context.Context, c *portal.Client, t deploy.Target, in SetDBSizeLimitArgs) (Message, error) {
			var limit *int
			if in.SizeLimitMB != 0 {
				if err := checkSizeLimitMB(in.SizeLimitMB); err != nil {
					return Message{}, err
				}
				limit = &in.SizeLimitMB
			}
			msg, err := c.SetDatabaseSizeLimit(ctx, t.Org, t.Project, t.Environment, in.Database, limit)
			if err != nil {
				return Message{}, err
			}
			if msg == "" {
				msg = "Size limit saved; it applies within 5 minutes."
			}
			return Message{Message: msg}, nil
		})
	tool(r, "goship_delete_database", "Delete a database and all of its data.", destructive,
		func(ctx context.Context, c *portal.Client, t deploy.Target, in DBArg) (Message, error) {
			if err := c.DeleteDatabase(ctx, t.Org, t.Project, t.Environment, in.Database); err != nil {
				return Message{}, err
			}
			return msgf("Database %s deleted from %s.", in.Database, t)
		})
	tool(r, "goship_bind_database", "Bind a database to an app, injecting its connection variables.", write,
		func(ctx context.Context, c *portal.Client, t deploy.Target, in DBBindArgs) (Message, error) {
			if err := c.BindDatabase(ctx, t.Org, t.Project, t.Environment, in.Database, in.App); err != nil {
				return Message{}, err
			}
			return msgf("Database %s bound to %s.", in.Database, in.App)
		})
	tool(r, "goship_unbind_database", "Unbind a database from an app, removing its connection variables. The data stays.", write,
		func(ctx context.Context, c *portal.Client, t deploy.Target, in DBBindArgs) (Message, error) {
			if err := c.UnbindDatabase(ctx, t.Org, t.Project, t.Environment, in.Database, in.App); err != nil {
				return Message{}, err
			}
			return msgf("Database %s unbound from %s.", in.Database, in.App)
		})
}

func checkSizeLimitMB(mb int) error {
	if mb < 10 {
		return fmt.Errorf("size limit %d MB is too small: the minimum is 10 MB", mb)
	}
	return nil
}
