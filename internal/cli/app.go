package cli

import (
	"bufio"
	"errors"
	"fmt"
	"time"

	"github.com/coffeece/goship/internal/deploy"
	"github.com/coffeece/goship/internal/portal"
	"github.com/coffeece/goship/internal/render"
	"github.com/spf13/cobra"
)

func newAppsCmd(app *App) *cobra.Command {
	return newTargetListCmd(app, "apps", "List your apps in the current project, or --all of them", (*portal.Client).Apps)
}

func newAppCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "app",
		Short: "Manage a single app",
	}
	cmd.AddCommand(
		appCreateCmd(app),
		appInfoCmd(app),
		appRemoveCmd(app),
		appLifecycleCmd(app, "start", "Start a stopped app"),
		appLifecycleCmd(app, "stop", "Stop an app"),
		appLifecycleCmd(app, "restart", "Restart an app"),
		appScaleCmd(app),
		appPlanCmd(app),
		appVisibilityCmd(app),
		appAccessCmd(app),
	)
	return cmd
}

func appCreateCmd(app *App) *cobra.Command {
	var req portal.CreateAppRequest

	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "Create an app in the current environment",
		Args:  cobra.ExactArgs(1),
		RunE: targetRunE(app, func(cmd *cobra.Command, t Target, args []string) error {
			req.Name = args[0]
			// Said before the request, as `deploy` does, so a wrong
			// environment is seen before anything is created in it. The line
			// is for people: -o json stays one document.
			if app.Global.Output != render.JSON {
				if err := app.Renderer().Message("Creating %s in %s", req.Name, t); err != nil {
					return err
				}
			}
			created, err := app.Portal().CreateApp(cmd.Context(), t.Org, t.Project, t.Environment, req)
			if err != nil {
				return err
			}
			if err := app.Renderer().Render(created); err != nil {
				return err
			}
			// The address is the app's from now on, with nothing behind it yet.
			if url := deploy.PublicURL(created); url != "" && app.Global.Output != render.JSON {
				if err := app.Renderer().Message("It will answer at %s after the first deploy.", url); err != nil {
					return err
				}
			}
			return printBilling(app, created.BillingStartsAt)
		}),
	}
	f := cmd.Flags()
	f.StringVar(&req.Platform, "platform", "", "platform: go, python, nodejs or static (required)")
	f.StringVar(&req.Plan, "plan", "", "plan slug (`goship plans`); required on GoShip's shared cluster, the cluster's default on one of your own when omitted")
	f.StringVar(&req.Description, "description", "", "human description")
	f.BoolVar(&req.Private, "private", false, "put a GoShip login page in front of the app from its first deploy")
	f.BoolVar(&req.Internal, "internal", false, "give the app no public address: a worker, or a service only your other apps call")
	f.BoolVar(&req.NoDomain, "no-domain", false, "attach no custom domain at all, even when the project or organization has a default")
	_ = cmd.MarkFlagRequired("platform")
	cmd.MarkFlagsMutuallyExclusive("private", "internal")

	return cmd
}

func appInfoCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "info <name>",
		Short: "Show an app and its units",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			// Read-only, so with nothing selected we locate the app across
			// every project rather than demanding `project use` first.
			t, err := app.TargetForApp(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			found, err := app.Portal().App(cmd.Context(), t.Org, t.Project, t.Environment, args[0])
			if err != nil {
				return app.explainTarget(cmd.Context(), t, err)
			}
			r := app.Renderer()
			if err := r.Render(found); err != nil {
				return err
			}
			if app.Global.Output == render.JSON {
				return nil
			}
			if found.Visibility == "private" {
				if err := r.Message("Access check: %s", accessCheckText(found.AccessCheck)); err != nil {
					return err
				}
			}
			if found.Visibility == "internal" && found.AccessCheck != nil {
				if err := r.Message("Address check: %s", addressCheckText(found.AccessCheck)); err != nil {
					return err
				}
			}
			if len(found.Units) == 0 {
				return nil
			}
			if err := r.Message(""); err != nil {
				return err
			}
			return r.Render(found.Units)
		},
	}
}

func accessCheckText(c *portal.AccessCheck) string {
	switch {
	case c == nil:
		return "pending"
	case c.OK:
		return fmt.Sprintf("protected (checked %s)", c.CheckedAt.Format(time.RFC3339))
	case c.Reason == portal.AccessCheckLoginCheckUnreachable:
		return fmt.Sprintf("REFUSING visitors on %s: the server can't reach GoShip's login check on port 8443; allow outbound TCP 8443 to api.goship.sh (checked %s)", c.Host, c.CheckedAt.Format(time.RFC3339))
	default:
		return fmt.Sprintf("NOT confirmed on %s (checked %s) — the app may be open", c.Host, c.CheckedAt.Format(time.RFC3339))
	}
}

// addressCheckText reads the check of an internal app: whether the address
// it had still answered from outside.
func addressCheckText(c *portal.AccessCheck) string {
	if c.OK {
		return fmt.Sprintf("address gone (checked from outside %s)", c.CheckedAt.Format(time.RFC3339))
	}
	return fmt.Sprintf("STILL ANSWERING on %s (checked %s); make the app public, then internal again", c.Host, c.CheckedAt.Format(time.RFC3339))
}

func appRemoveCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:     "rm <name>",
		Aliases: []string{"remove", "delete"},
		Short:   "Delete an app and everything it runs",
		Args:    cobra.ExactArgs(1),
		RunE: targetRunE(app, func(cmd *cobra.Command, t Target, args []string) error {
			if err := confirm(cmd, app.Global.Yes, "Delete app %q in %s? This cannot be undone.", args[0], t); err != nil {
				return err
			}
			if err := app.Portal().DeleteApp(cmd.Context(), t.Org, t.Project, t.Environment, args[0]); err != nil {
				return err
			}
			return app.Renderer().Message("App %s deleted from %s.", args[0], t)
		}),
	}
}

func appLifecycleCmd(app *App, action, short string) *cobra.Command {
	return &cobra.Command{
		Use:   action + " <name>",
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: targetRunE(app, func(cmd *cobra.Command, t Target, args []string) error {
			if err := app.Portal().Lifecycle(cmd.Context(), t.Org, t.Project, t.Environment, args[0], action); err != nil {
				return err
			}
			return app.Renderer().Message("App %s: %s requested.", args[0], action)
		}),
	}
}

func appScaleCmd(app *App) *cobra.Command {
	var units int

	cmd := &cobra.Command{
		Use:   "scale <name> --units <n>",
		Short: "Set how many units the app runs",
		Args:  cobra.ExactArgs(1),
		RunE: targetRunE(app, func(cmd *cobra.Command, t Target, args []string) error {
			if err := app.Portal().ScaleApp(cmd.Context(), t.Org, t.Project, t.Environment, args[0], units); err != nil {
				return err
			}
			return app.Renderer().Message("App %s scaled to %d unit(s).", args[0], units)
		}),
	}
	cmd.Flags().IntVar(&units, "units", 0, "number of units (required)")
	_ = cmd.MarkFlagRequired("units")

	return cmd
}

func appPlanCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "plan <name> <plan>",
		Short: "Move the app to another plan",
		Args:  cobra.ExactArgs(2),
		RunE: targetRunE(app, func(cmd *cobra.Command, t Target, args []string) error {
			ch, err := app.Portal().SetAppPlan(cmd.Context(), t.Org, t.Project, t.Environment, args[0], args[1])
			if err != nil {
				return err
			}
			return reportChange(app, ch, "App %s moved to plan %s.", args[0], args[1])
		}),
	}
}

func confirm(cmd *cobra.Command, yes bool, format string, args ...any) error {
	if yes {
		return nil
	}
	answer, err := prompt(bufio.NewReader(cmd.InOrStdin()), cmd.ErrOrStderr(), fmt.Sprintf(format, args...)+" [y/N] ")
	if err != nil {
		return err
	}
	if answer != "y" && answer != "yes" {
		return errors.New("aborted")
	}
	return nil
}
