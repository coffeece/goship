package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coffeece/goship/internal/deploy"
	"github.com/coffeece/goship/internal/portal"
	"github.com/coffeece/goship/internal/render"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// clusterPollInterval is how often followCluster checks a provisioning
// cluster; a package var so tests don't wait for the real thing.
var clusterPollInterval = 3 * time.Second

// clock is the time the cluster commands see; a package var so tests can fix it.
var clock = time.Now

// stdinIsTTY says whether standard input is a terminal, which is what tells
// `cluster create` it may prompt for a missing --region or --size instead of
// failing outright. It must run before stdin is wrapped in a bufio.Reader,
// which hides the *os.File. A package var so tests, whose stdin is a
// strings.Reader, can force it either way.
var stdinIsTTY = func(cmd *cobra.Command) bool {
	in := cmd.InOrStdin()
	if in == os.Stdin {
		return term.IsTerminal(int(os.Stdin.Fd()))
	}
	f, ok := in.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

func newClusterCreateCmd(app *App) *cobra.Command {
	var cloudRef, region, size, host, sshUser, sshKeyFile, kubeconfig string
	var port, nodes, maxNodes int
	var environments []string
	var server, kubernetes, noWait bool
	var timeout time.Duration

	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "Create a cluster: --server adds one you have with a command, --cloud provisions a machine or, with --kubernetes, a Kubernetes cluster on a connected account",
		Long: "Creates a cluster in one of three ways: --server prints one command to run\n" +
			"on a server you already have, and the installation follows once it runs;\n" +
			"--cloud provisions a fresh machine on a connected cloud account; --host\n" +
			"connects a server over SSH with a key you pass (for automation). Exactly\n" +
			"one of the three is required.\n\n" +
			"With --cloud on a terminal, a missing --region or --size is asked for\n" +
			"interactively from the account's live catalog; piped in or scripted, both\n" +
			"must be passed.\n\n" +
			"--cloud --kubernetes creates a Kubernetes cluster that the provider runs in\n" +
			"your account (Google Cloud), with --nodes nodes of machine type --size;\n" +
			"--max-nodes lets it add nodes up to that many. On Google Cloud --region is\n" +
			"a zone, such as southamerica-east1-a; `goship cloud kubernetes <account>`\n" +
			"lists the zones and, with --region <zone>, the machine types. All four are\n" +
			"required, nothing is asked for, and the provider bills the cluster to your\n" +
			"account. Before creating it, the command says GoShip's monthly band for the\n" +
			"nodes' total vCPUs and the band --max-nodes can reach; GoShip bills the\n" +
			"highest band a cluster reaches in a billing period, even after it shrinks.\n" +
			"When the account's connection does not allow Kubernetes clusters\n" +
			"yet, the command says how to update it and creates nothing. When the\n" +
			"project holds clusters GoShip did not create, it names them first on\n" +
			"stderr: GoShip's role can administer those too.\n\n" +
			"A cluster belongs to the organization: an environment runs on it once\n" +
			"`goship environment create --cluster` names it. --environment points\n" +
			"existing environments at the new cluster so they run on it once it is\n" +
			"active (the dashboard's Environments page does the same).",
		Args: cobra.ExactArgs(1),
		RunE: orgRunE(app, func(cmd *cobra.Command, org string, args []string) error {
			if err := kubernetesFlagsError(cmd, nodes, maxNodes); err != nil {
				return err
			}
			path, err := createPath(cmd)
			if err != nil {
				return err
			}

			// Asked before the wrap below, which hides the *os.File the check
			// needs.
			tty := stdinIsTTY(cmd)

			// A single bufio.Reader shared for the life of the command: a fresh
			// one per prompt would swallow whatever the previous prompt's read
			// already buffered off stdin (see prompt's doc comment), which would
			// lose the answer to --size right after --region was asked.
			cmd.SetIn(bufio.NewReader(cmd.InOrStdin()))

			name := args[0]
			req := portal.CreateClusterRequest{Name: name, Environments: environments}
			var where, provider string

			switch path {
			case "cloud":
				account, err := deploy.ResolveCloudAccount(cmd.Context(), app.Portal(), org, cloudRef)
				if err != nil {
					return err
				}
				req.CloudAccountID = account.ID
				provider = account.Provider

				if kubernetes {
					opts, err := kubernetesOptions(cmd, app, org, account, region)
					if err != nil {
						return err
					}
					// Said before anything is created; a notice, not a question.
					if notice := deploy.OtherClustersNotice(opts); notice != "" {
						fmt.Fprintln(cmd.ErrOrStderr(), printable(notice))
					}
					req.Kind, req.Region, req.Size, req.Nodes, req.MaxNodes = "kubernetes", region, size, nodes, maxNodes
					// What GoShip charges is said before anything is created; an
					// unknown price is said too, and does not stop the create.
					if app.Global.Output != render.JSON {
						q := deploy.QuoteKubernetesBand(cmd.Context(), app.Portal(), opts, size, nodes, maxNodes)
						fmt.Fprintln(cmd.OutOrStdout(), printable(q.Summary))
					}
					where = fmt.Sprintf("%s (%s, %s, %s of %s", printable(account.Label), kubernetesName(opts.Version), region, plural(nodes, "node"), size)
					if maxNodes > nodes {
						where += fmt.Sprintf(", scales to %d", maxNodes)
					}
					where += ")"
					break
				}

				if region == "" {
					if !tty {
						return errors.New("--region is required (not a terminal to prompt)")
					}
					regions, err := app.Portal().CloudRegions(cmd.Context(), org, account.ID)
					if err != nil {
						return err
					}
					chosen, err := pick(cmd, "region", regions, regionChoiceLabel)
					if err != nil {
						return err
					}
					region = chosen.Slug
				}
				req.Region = region

				if size == "" {
					if !tty {
						return errors.New("--size is required (not a terminal to prompt)")
					}
					sizes, err := app.Portal().CloudSizes(cmd.Context(), org, account.ID, region)
					if err != nil {
						return err
					}
					chosen, err := pick(cmd, "size", sizes, sizeChoiceLabel)
					if err != nil {
						return err
					}
					size = chosen.Slug
				}
				req.Size = size
				where = fmt.Sprintf("%s (%s, %s)", account.Label, region, size)

			case "host":
				if sshKeyFile == "" {
					return errors.New("--ssh-key is required with --host")
				}
				key, err := os.ReadFile(sshKeyFile)
				if err != nil {
					return err
				}
				req.Type = "vps"
				req.Host = host
				req.Port = port
				req.SSHUser = sshUser
				req.SSHKey = string(key)
				where = fmt.Sprintf("your machine (%s:%d, %s)", host, port, sshUser)

			case "server":
				req.Server = true
				where = "your server"

			case "kubeconfig":
				data, err := os.ReadFile(kubeconfig)
				if err != nil {
					return err
				}
				req.Type = "kubernetes"
				req.Kubeconfig = string(data)
				where = "your Kubernetes cluster"
			}

			created, err := app.Portal().CreateCluster(cmd.Context(), org, req)
			if err != nil {
				return deploy.WithProvider(provider, err)
			}

			// JSON is for scripts: hand back the created cluster, nothing more.
			if app.Global.Output == render.JSON {
				return app.Renderer().Render(created)
			}

			fmt.Fprintf(cmd.OutOrStdout(), "Creating cluster %s on %s\n", name, where)
			// Said from the answer, not the flag: without --environment the API
			// picks the environments with no working cluster.
			if len(created.Environments) > 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "Environments %s run on it once it is active.\n", strings.Join(created.Environments, ", "))
			}
			for _, np := range created.EnvironmentsNotPointed {
				fmt.Fprintf(cmd.OutOrStdout(), "Environment %s could not be pointed at it: %s. Point it from %s/orgs/%s/environments.\n",
					np.Environment, np.Error, app.Portal().DashboardURL(), org)
			}
			if created.Install != nil {
				fmt.Fprintln(cmd.OutOrStdout())
				printInstall(cmd.OutOrStdout(), created)
				if noWait {
					fmt.Fprintf(cmd.OutOrStdout(), "Follow it: goship cluster info %s\n", created.Name)
					return nil
				}
			}
			if noWait {
				return app.Renderer().Message(
					"Cluster %s requested; not waiting for it to come up (--no-wait). `goship clusters` shows its status.",
					created.Name)
			}

			ctx, stop := interruptible(cmd.Context())
			defer stop()
			return followCluster(ctx, app.Portal(), followOpts{
				out: cmd.OutOrStdout(), errw: cmd.ErrOrStderr(), verbose: app.Global.Verbose,
				org: org, id: created.ID, name: created.Name, timeout: timeout,
				waiting: clusterWaiting(created),
				gap:     created.Install != nil,
			})
		}),
	}

	f := cmd.Flags()
	f.StringVar(&cloudRef, "cloud", "", "cloud account id or label to provision the machine on")
	f.StringVar(&region, "region", "", "region slug (see `goship cloud regions`); prompted on a terminal when omitted; with --kubernetes on Google Cloud, a zone such as southamerica-east1-a (see `goship cloud kubernetes`)")
	f.StringVar(&size, "size", "", "size slug (see `goship cloud sizes`); prompted on a terminal when omitted; with --kubernetes, the nodes' machine type")
	f.BoolVar(&kubernetes, "kubernetes", false, "with --cloud: a Kubernetes cluster the provider runs in your account, instead of a machine")
	f.IntVar(&nodes, "nodes", 0, "with --kubernetes: how many nodes (required)")
	f.IntVar(&maxNodes, "max-nodes", 0, "with --kubernetes: let the cluster add nodes up to this many; 0 keeps --nodes fixed")
	f.BoolVar(&server, "server", false, "add a server you already have: prints one command to run on it")
	f.StringVar(&host, "host", "", "the server's public IPv4 address")
	f.IntVar(&port, "port", 22, "SSH port")
	f.StringVar(&sshUser, "ssh-user", "root", "SSH user")
	f.StringVar(&sshKeyFile, "ssh-key", "", "path to a private key with access to the host (automation; --server needs no key)")
	f.StringVar(&kubeconfig, "kubeconfig", "", "path to the kubeconfig of a Kubernetes cluster you already have")
	// Connecting a Kubernetes cluster is coming soon; whoever still passes
	// the flag gets the API's answer.
	_ = f.MarkHidden("kubeconfig")
	f.StringSliceVar(&environments, "environment", nil, "slug of an environment to run on the new cluster once it is active (repeatable or comma-separated; default: every environment with no working cluster)")
	f.BoolVar(&noWait, "no-wait", false, "return once the cluster is requested, without following provisioning")
	f.DurationVar(&timeout, "timeout", 30*time.Minute, "how long to follow provisioning before giving up; 0 follows until it ends (the cluster keeps provisioning either way)")

	return cmd
}

// kubernetesFlagsError refuses, before any call, flags --kubernetes needs
// and does not have, and flags only it reads given without it.
func kubernetesFlagsError(cmd *cobra.Command, nodes, maxNodes int) error {
	flags := cmd.Flags()
	if !flags.Changed("kubernetes") {
		for _, name := range []string{"nodes", "max-nodes"} {
			if flags.Changed(name) {
				return fmt.Errorf("--%s only applies with --kubernetes", name)
			}
		}
		return nil
	}
	for _, name := range []string{"server", "host", "ssh-key", "ssh-user", "port", "kubeconfig"} {
		if flags.Changed(name) {
			return fmt.Errorf("--kubernetes cannot be used with --%s", name)
		}
	}
	for _, name := range []string{"cloud", "region", "size", "nodes"} {
		if !flags.Changed(name) || flags.Lookup(name).Value.String() == "" {
			return fmt.Errorf("--kubernetes needs --cloud, --region, --size and --nodes (missing --%s)", name)
		}
	}
	if nodes < 1 {
		return errors.New("--nodes must be at least 1")
	}
	if maxNodes < 0 {
		return errors.New("--max-nodes cannot be negative")
	}
	return nil
}

// kubernetesOptions reads whether the account can have a Kubernetes cluster
// in region. An account that is not ready gets how to update it on stderr,
// and the command exits 1 without creating anything.
func kubernetesOptions(cmd *cobra.Command, app *App, org string, account *portal.CloudAccount, region string) (*portal.KubernetesOptions, error) {
	opts, err := deploy.KubernetesOptions(cmd.Context(), app.Portal(), org, account.ID, region)
	if refusal, ok := errors.AsType[deploy.KubernetesRefusal](err); ok {
		return nil, errors.New(printable(string(refusal)))
	}
	if err != nil {
		return nil, deploy.WithProvider(account.Provider, err)
	}
	if opts.Ready {
		return opts, nil
	}
	if app.Global.Output == render.JSON {
		if err := app.Renderer().Render(opts); err != nil {
			return nil, err
		}
		return nil, ExitCode(1)
	}
	w := cmd.ErrOrStderr()
	for _, line := range deploy.KubernetesUpdateLines(account, opts, app.Portal().DashboardURL(), org) {
		fmt.Fprintln(w, printable(line))
	}
	fmt.Fprintln(w, "After the update, run this command again.")
	return nil, ExitCode(1)
}

// kubernetesName is "Kubernetes" with the version a new cluster would run.
func kubernetesName(version string) string {
	if v := printable(version); v != "" {
		return "Kubernetes " + v
	}
	return "Kubernetes"
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// regionChoiceLabel is a portal.CloudRegion as one line of a `pick` prompt.
func regionChoiceLabel(r portal.CloudRegion) string {
	return fmt.Sprintf("%s — %s, %s", r.Slug, r.Label, r.Country)
}

// sizeChoiceLabel is a portal.CloudSize as one line of a `pick` prompt,
// reusing the same row shown by `goship cloud sizes` so the two never drift.
// A price the catalog lacks is left out rather than shown as a bare dash.
func sizeChoiceLabel(s portal.CloudSize) string {
	row := newSizeRow(s)
	label := fmt.Sprintf("%s — %d vCPU, %s RAM, %s disk", row.Slug, row.VCPU, row.Memory, row.Disk)
	if s.PriceMonthly != nil {
		label += ", " + row.Provider
	}
	if s.Band != nil {
		label += " (GoShip " + row.GoShip + ")"
	}
	return label
}

// createPaths are the ways `cluster create` makes a cluster, each with the
// flags only it reads.
var createPaths = []struct {
	flag string
	only []string
}{
	{"cloud", []string{"region", "size"}},
	{"host", []string{"port", "ssh-user", "ssh-key"}},
	{"server", nil},
	{"kubeconfig", nil},
}

// createPath is the one path the flags chose. Flags that only mean something
// on another path are refused rather than silently ignored.
func createPath(cmd *cobra.Command) (string, error) {
	var chosen []string
	for _, p := range createPaths {
		v := cmd.Flags().Lookup(p.flag).Value
		if v.Type() == "bool" && v.String() == "true" || v.Type() != "bool" && v.String() != "" {
			chosen = append(chosen, p.flag)
		}
	}
	if len(chosen) != 1 {
		return "", errors.New("pass exactly one of --cloud, --host or --server")
	}
	for _, p := range createPaths {
		if p.flag == chosen[0] {
			continue
		}
		for _, name := range p.only {
			if cmd.Flags().Changed(name) {
				return "", fmt.Errorf("--%s only applies with --%s", name, p.flag)
			}
		}
	}
	return chosen[0], nil
}

// pick shows items numbered on stderr and reads a choice from stdin.
func pick[T any](cmd *cobra.Command, label string, items []T, show func(T) string) (T, error) {
	var zero T
	if len(items) == 0 {
		return zero, fmt.Errorf("no %s available", label)
	}
	errw := cmd.ErrOrStderr()
	fmt.Fprintf(errw, "%s:\n", label)
	for i, it := range items {
		fmt.Fprintf(errw, "  %2d) %s\n", i+1, show(it))
	}
	ans, err := prompt(bufio.NewReader(cmd.InOrStdin()), errw, fmt.Sprintf("Choose a %s [1-%d]: ", label, len(items)))
	if err != nil {
		return zero, err
	}
	n, err := strconv.Atoi(ans)
	if err != nil || n < 1 || n > len(items) {
		return zero, fmt.Errorf("invalid choice %q", ans)
	}
	return items[n-1], nil
}

// maxPollRetries is how many transient failures in a row a polling loop
// rides out before it gives up.
const maxPollRetries = 3

// pollRetrier lets a polling loop ride out a flaky network or a 5xx from the
// API, while anything the API refused outright (a 4xx) still ends it at once.
type pollRetrier struct {
	errw   io.Writer
	failed int
}

// retry reports whether err is worth another poll, noting it on stderr.
func (r *pollRetrier) retry(err error) bool {
	if !transient(err) || r.failed >= maxPollRetries {
		return false
	}
	r.failed++
	fmt.Fprintf(r.errw, "%v; retrying…\n", err)
	return true
}

func (r *pollRetrier) ok() { r.failed = 0 }

func transient(err error) bool {
	if apiErr, ok := errors.AsType[*portal.Error](err); ok {
		return apiErr.Status >= 500
	}
	var netErr net.Error
	return errors.As(err, &netErr)
}

// errFollowTimeout is the cause a follow's context carries when --timeout,
// not Ctrl-C, ended it.
var errFollowTimeout = errors.New("follow timed out")

type followOpts struct {
	out, errw io.Writer
	verbose   bool
	org       string
	id        string
	name      string
	timeout   time.Duration
	// waiting is what the caller last saw: the cluster waits for its server.
	waiting bool
	// gap sets the stages off from a block the caller printed above them.
	gap bool
	// scale follows a managed cluster's scale, which starts at stage first
	// and ends active, with a resize message when it failed.
	scale bool
	first string
}

// followCluster polls a newly created cluster until it comes up or fails,
// driving a progress view the same way a deploy's steps are drawn: one line
// per stage. Ending the follow early — Ctrl-C or --timeout — leaves the
// cluster provisioning, so neither marks the running stage failed.
func followCluster(ctx context.Context, client *portal.Client, o followOpts) error {
	if o.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeoutCause(ctx, o.timeout, errFollowTimeout)
		defer cancel()
	}

	p := newClusterProgress(o.out, o.verbose)
	p.gap = o.gap
	retrier := &pollRetrier{errw: o.errw}
	last := printable(o.first)
	if last != "" {
		p.Begin(last)
	}
	keeps := "keeps provisioning"
	if o.scale {
		keeps = "keeps changing"
	}
	waiting := o.waiting
	ticker := time.NewTicker(clusterPollInterval)
	defer ticker.Stop()

	stopped := func() error {
		p.Finish(portal.ErrStreamCut)
		if waiting {
			if errors.Is(context.Cause(ctx), errFollowTimeout) {
				return fmt.Errorf("still waiting for the server: run the command there, then goship cluster info %s", o.name)
			}
			fmt.Fprintf(o.errw, "Stopped following; the cluster still waits for the server: run the command there, then goship cluster info %s\n", o.name)
			return nil
		}
		if errors.Is(context.Cause(ctx), errFollowTimeout) {
			return fmt.Errorf("stopped following cluster %s after %s (--timeout); it %s — run `goship cluster info %s`", o.name, o.timeout, keeps, o.name)
		}
		fmt.Fprintf(o.errw, "Stopped following; the cluster %s — run `goship cluster info %s`\n", keeps, o.name)
		return nil
	}

	for {
		c, err := client.Cluster(ctx, o.org, o.id)
		switch {
		case err != nil && ctx.Err() != nil:
			return stopped()
		case err != nil && retrier.retry(err):
		case err != nil:
			p.Finish(err)
			return err
		default:
			retrier.ok()
			c.Stage = printable(c.Stage)
			waiting = clusterWaiting(c)
			if c.Stage != last {
				if last != "" {
					p.Done(last, "")
				}
				if c.Stage != "" {
					p.Begin(c.Stage)
				}
				last = c.Stage
			}

			switch c.Status {
			case "active":
				if o.scale && c.ResizeMessage != "" {
					failure := errors.New(printable(deploy.OneLine(c.ResizeMessage)))
					p.Finish(failure)
					return failure
				}
				p.Done(last, "")
				p.Finish(nil)
				if o.scale {
					fmt.Fprintf(o.out, "Cluster %s is scaled.\n", c.Name)
					return nil
				}
				fmt.Fprintf(o.out, "Cluster %s is ready.\n", c.Name)
				return nil
			case "error":
				p.Finish(errors.New(c.ErrorMessage))
				// The reason belongs in the follow output itself, not only in
				// the error cobra prints once the command unwinds.
				printFailure(o.out, c)
				return clusterFailure(c)
			}
		}

		select {
		case <-ctx.Done():
			return stopped()
		case <-ticker.C:
		}
	}
}

// newClusterProgress is a progress view whose live rows fit every stage
// title of a cluster, so their durations line up.
func newClusterProgress(out io.Writer, verbose bool) *progress {
	p := newProgress(out, verbose)
	for _, stage := range clusterStages {
		p.titleWidth = max(p.titleWidth, utf8.RuneCountInString(stageTitle(stage)))
	}
	return p
}

// clusterWaiting says the cluster waits for its server to run the command.
// Any other status but active and error is an installation still under way.
func clusterWaiting(c *portal.Cluster) bool {
	return c.Status == "pending" && c.Stage == "waiting_server"
}

// printFailure says what went wrong with a failed cluster and the ways out
// the API says this caller may take.
func printFailure(w io.Writer, c *portal.Cluster) {
	printFailureReason(w, c)
	if c.CanRetry {
		fmt.Fprintf(w, "Try again: goship cluster retry %s\n", c.Name)
	}
	if c.CanNewCommand {
		fmt.Fprintf(w, "New command: goship cluster command %s\n", c.Name)
	}
}

// printFailureReason is the failure's code and sentence. Both can carry what
// a server reported, so they are cleaned before they reach the terminal.
func printFailureReason(w io.Writer, c *portal.Cluster) {
	if c.FailureCode != "" {
		fmt.Fprintf(w, "Failure: %s\n", printable(c.FailureCode))
	}
	if c.ErrorMessage != "" {
		fmt.Fprintln(w, printableText(c.ErrorMessage))
	}
	if hint := deploy.KubernetesUpdateHint(c); hint != "" {
		fmt.Fprintln(w, hint)
	}
}

func clusterFailure(c *portal.Cluster) error {
	msg := "cluster " + c.Name + " failed"
	if stage := printable(c.Stage); stage != "" {
		// The titles read as a sentence once lowercased: "while installing Kubernetes".
		t := stageTitle(stage)
		r, size := utf8.DecodeRuneInString(t)
		msg += " while " + string(unicode.ToLower(r)) + t[size:]
	}
	if c.ErrorMessage != "" {
		msg += ": " + printableText(c.ErrorMessage)
	}
	return errors.New(msg)
}

// stageTitle is the reader-facing name for one of a cluster's provisioning
// stages — the same words progress.Begin/Done show while it runs.
func stageTitle(stage string) string {
	if t, ok := stepTitles[stage]; ok {
		return t
	}
	return stage
}
