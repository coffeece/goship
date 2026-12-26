package cli

import (
	"github.com/coffeece/goship/internal/portal"
	"github.com/coffeece/goship/internal/render"
	"github.com/spf13/cobra"
)

// projectEnvironmentRow is one line of `project environments`.
type projectEnvironmentRow struct {
	Environment string `table:"ENVIRONMENT"`
	Cluster     string `table:"CLUSTER"`
	Pinned      string `table:"PINNED"`
	Apps        int    `table:"APPS"`
	Databases   int    `table:"DATABASES"`
	Volumes     int    `table:"VOLUMES"`
	AppsAnswer  string `table:"APPS ANSWER AT"`
}

func projectEnvironmentRows(envs []portal.ProjectEnvironment) []projectEnvironmentRow {
	rows := make([]projectEnvironmentRow, 0, len(envs))
	for _, e := range envs {
		row := projectEnvironmentRow{
			Environment: e.Environment.Slug, Cluster: e.Cluster.Name, Pinned: "no",
			Apps: e.Apps, Databases: e.Databases, Volumes: e.Volumes,
		}
		if e.Pinned {
			row.Pinned = "yes"
		}
		if e.AppsDomain != "" {
			row.AppsAnswer = "<app>." + e.AppsDomain
		}
		rows = append(rows, row)
	}
	return rows
}

func newProjectEnvironmentsCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "environments",
		Short: "List the project's environments: the cluster of each, what it holds and where its apps answer",
		Long: "List the project's environments: the cluster the project runs on in each, what it holds there and\n" +
			"where its apps answer. On a cluster of your own the project's apps share one domain per environment,\n" +
			"<app>.<code>.<apps domain>, which exists from the project's first app there. On GoShip's shared\n" +
			"cluster every app has an address of its own: `goship app info <name>`.",
		Args: cobra.NoArgs,
		RunE: projectRunE(app, func(cmd *cobra.Command, t Target, _ []string) error {
			envs, err := app.Portal().ProjectEnvironments(cmd.Context(), t.Org, t.Project)
			if err != nil {
				return err
			}
			if app.Global.Output == render.JSON {
				return app.Renderer().Render(envs)
			}
			return app.Renderer().Render(projectEnvironmentRows(envs))
		}),
	}
}
