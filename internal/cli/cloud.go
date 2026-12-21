package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/coffeece/goship/internal/deploy"
	"github.com/coffeece/goship/internal/oauthlogin"
	"github.com/coffeece/goship/internal/portal"
	"github.com/coffeece/goship/internal/render"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// openURL is a package var so tests can stand in for the browser.
var openURL = oauthlogin.OpenBrowser

// ticketPollInterval is how often `cloud connect` checks an OAuth ticket's
// outcome; a package var so tests don't wait for the real thing.
var ticketPollInterval = 2 * time.Second

// oauthConnectTimeout bounds how long a person is made to wait on the
// browser round trip before the CLI gives up; a package var so tests don't
// wait for the real thing.
var oauthConnectTimeout = 10 * time.Minute

// gcloudAccount reports the account gcloud is signed in as, or "" when
// gcloud (or the bash and curl the setup command needs) is missing or
// signed out. runSetup runs the setup command. Package vars so tests need
// no gcloud and run no shell.
var gcloudAccount = func(ctx context.Context) string {
	for _, tool := range []string{"gcloud", "bash", "curl"} {
		if _, err := exec.LookPath(tool); err != nil {
			return ""
		}
	}
	out, err := exec.CommandContext(ctx, "gcloud", "auth", "list", "--filter=status:ACTIVE", "--format=value(account)").Output()
	if err != nil {
		return ""
	}
	account, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return account
}

var runSetup = func(ctx context.Context, command string, stdout, stderr io.Writer) error {
	c := exec.CommandContext(ctx, "bash", "-c", command) //nolint:gosec // callers only pass a command checkGCPSetupCommand accepted
	c.Stdout, c.Stderr = stdout, stderr
	return c.Run()
}

// gcpProjectID is checked because --gcp-project is appended to a shell
// command.
var gcpProjectID = deploy.GCPProjectID

// gcpSetupCommand and gcpKubernetesSetupCommand are the one shape of setup
// command the CLI will show or pipe into bash, for a plain connect and one
// that asked for the Kubernetes permissions; anything else from the API is
// refused unrun.
var (
	gcpSetupCommand           = gcpSetupShape("connect")
	gcpKubernetesSetupCommand = gcpSetupShape("connect-kubernetes")
)

func gcpSetupShape(script string) *regexp.Regexp {
	return regexp.MustCompile(`^curl -fsSL https?://[A-Za-z0-9.-]+(:[0-9]+)?/gcp/` + script + `\.sh \| bash -s -- [a-z0-9-]+ [a-f0-9]{64}( --project [a-z][a-z0-9-]{4,28}[a-z0-9])?$`)
}

// checkGCPSetupCommand refuses a command of any other shape than the one
// asked for. A GoShip that ignored the ask answers the plain script, which
// would connect without the Kubernetes permissions.
func checkGCPSetupCommand(command string, kubernetes bool) error {
	switch {
	case !kubernetes && gcpSetupCommand.MatchString(command),
		kubernetes && gcpKubernetesSetupCommand.MatchString(command):
		return nil
	case kubernetes && gcpSetupCommand.MatchString(command):
		return errors.New("this GoShip does not offer Kubernetes clusters on Google Cloud yet")
	}
	return errors.New("the setup command from the API has an unexpected shape; update the goship CLI")
}

var gcpConnectTimeout = 30 * time.Minute

func newCloudCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cloud",
		Short: "Connect the cloud accounts your clusters and database servers run in",
		Long: "Connect the cloud accounts your clusters and database servers run in.\n\n" +
			"A cloud account belongs to the organization: every project can use it.",
	}

	providers := &cobra.Command{
		Use:   "providers",
		Short: "List the cloud providers GoShip can connect",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			list, err := app.Portal().CloudProviders(cmd.Context())
			if err != nil {
				return err
			}
			return app.Renderer().Render(list)
		},
	}

	// Only admins may see cloud accounts, so --all skips the organizations
	// where you are not rather than failing on the first.
	list := newOrgListCmd(app, "list", "List the cloud accounts of the current organization, or --all of them", (*portal.Client).CloudAccounts, skipForbiddenPlaces)
	list.RunE = refuseProjectFlag(list.RunE)

	cmd.AddCommand(providers, list, newCloudConnectCmd(app), newCloudRegionsCmd(app), newCloudSizesCmd(app), newCloudKubernetesCmd(app), newCloudDisconnectCmd(app))
	return cmd
}

func newCloudConnectCmd(app *App) *cobra.Command {
	var label string
	var apiKeyStdin bool
	var roleARN string
	var accessKeysStdin bool
	var gcpProject, projectNumber, accountRef string
	var kubernetes bool

	cmd := &cobra.Command{
		Use:   "connect <provider>",
		Short: "Connect a cloud account",
		Long: "Connects a cloud account so `goship cluster create --cloud` can provision\n" +
			"machines on it. An OAuth provider opens the browser; an API-key provider\n" +
			"reads the key from stdin (--api-key-stdin) or prompts for it, and --account\n" +
			"replaces the key of an account already connected, keeping its clusters.\n" +
			"A provider that is coming soon (see `goship cloud providers`) takes no new\n" +
			"account; --account still reconnects one connected before.\n" +
			"AWS with no flags opens the console with the GoShip stack prefilled and waits for it\n" +
			"(when this GoShip supports it); otherwise it connects through an IAM role (--role-arn,\n" +
			"or a guided flow in a terminal) or, as a fallback, access keys read from stdin (--access-keys-stdin).\n" +
			"\nGoogle Cloud with no flags runs GoShip's setup script with your local gcloud (after asking),\n" +
			"or prints the command to run in Cloud Shell, and waits for it. --project-number connects a\n" +
			"project that is already set up; the Google Cloud project id is --gcp-project.\n" +
			"\n--kubernetes also asks Google Cloud for the Kubernetes permissions, which\n" +
			"`goship cluster create --kubernetes` needs. " + deploy.GCPKubernetesScope,
		Args: cobra.ExactArgs(1),
	}
	cmd.Flags().StringVar(&label, "label", "", "name for the account (defaults to the provider's name; for AWS, the account id)")
	cmd.Flags().BoolVar(&apiKeyStdin, "api-key-stdin", false, "read the API key from stdin instead of prompting")
	cmd.Flags().StringVar(&roleARN, "role-arn", "", "AWS: the RoleArn output of the GoShip CloudFormation stack")
	cmd.Flags().BoolVar(&accessKeysStdin, "access-keys-stdin", false, "AWS: read the access key id and secret from stdin, one per line")
	cmd.Flags().StringVar(&gcpProject, "gcp-project", "", "Google Cloud: the project id to set up (the script asks when omitted)")
	cmd.Flags().StringVar(&projectNumber, "project-number", "", "Google Cloud: connect a project already set up, by its number")
	cmd.Flags().StringVar(&accountRef, "account", "", "API-key providers: the account (id or label) whose key this one replaces")
	cmd.Flags().BoolVar(&kubernetes, "kubernetes", false, "Google Cloud: also give GoShip's role the Kubernetes permissions, for Kubernetes clusters Google runs")

	cmd.RunE = cloudRunE(app, func(cmd *cobra.Command, org string, args []string) error {
		if kubernetes && args[0] != "gcp" {
			return errors.New("--kubernetes only applies to Google Cloud (gcp)")
		}
		if kubernetes && projectNumber != "" {
			return errors.New("--kubernetes runs GoShip's setup script, so it does not work with --project-number")
		}
		p, err := findCloudProvider(cmd.Context(), app.Portal(), args[0])
		if err != nil {
			return err
		}
		switch p.Status {
		case "soon":
			// An account connected before still reconnects; the API decides.
			if accountRef == "" {
				return fmt.Errorf("%s is coming soon: a new account cannot be connected yet", p.Label)
			}
		case "unavailable":
			return fmt.Errorf("%s is not available right now on this GoShip; ask the operator", p.Label)
		}
		// Only the setup script carries the ask; any other flow would connect
		// without it.
		if kubernetes && p.Kind != "federated" {
			return errors.New("this GoShip connects Google Cloud in a way that cannot ask for the Kubernetes permissions; update the connection from the dashboard's Add cluster page")
		}

		if accountRef != "" && p.Kind != "api_key" {
			return fmt.Errorf("--account only applies to API-key providers; connecting the same %s account again replaces it in place", p.Label)
		}
		accountLabel := label
		if accountLabel == "" {
			accountLabel = p.Label
		}

		switch p.Kind {
		case "oauth":
			if label != "" {
				fmt.Fprintf(cmd.ErrOrStderr(), "--label ignored: label is set from your %s team; rename it in the dashboard.\n", p.Label)
			}
			return connectCloudOAuth(cmd, app, org, p)
		case "api_key":
			return connectCloudAPIKey(cmd, app, org, p, accountLabel, accountRef, apiKeyStdin)
		case "federated":
			switch p.Name {
			case "aws":
				return connectCloudAWS(cmd, app, org, p, label, roleARN, accessKeysStdin)
			case "gcp":
				return connectCloudGCP(cmd, app, org, p, label, gcpProject, projectNumber, kubernetes)
			}
			return fmt.Errorf("cloud provider %s has an unsupported connection kind %q", p.Name, p.Kind)
		default:
			return fmt.Errorf("cloud provider %s has an unsupported connection kind %q", p.Name, p.Kind)
		}
	})
	return cmd
}

func findCloudProvider(ctx context.Context, client *portal.Client, name string) (*portal.CloudProvider, error) {
	providers, err := client.CloudProviders(ctx)
	if err != nil {
		return nil, err
	}
	for i := range providers {
		if providers[i].Name == name {
			return &providers[i], nil
		}
	}
	return nil, fmt.Errorf("unknown cloud provider %q", name)
}

// connectCloudOAuth drives the browser round trip: open the authorize URL,
// then poll the ticket the API handed back until it settles or the 10-minute
// timeout (or Ctrl-C) ends the wait first.
func connectCloudOAuth(cmd *cobra.Command, app *App, org string, p *portal.CloudProvider) error {
	ctx, stop := interruptible(cmd.Context())
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, oauthConnectTimeout)
	defer cancel()

	authorizeURL, ticket, err := app.Portal().BeginCloudOAuth(ctx, org, p.Name)
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "Opening your browser to connect %s. If nothing opens, visit:\n\n  %s\n\n"+
		"Sign in to GoShip in that browser if asked, then open the link again.\n", p.Label, authorizeURL)
	_ = openURL(authorizeURL)
	return waitForTicket(ctx, cmd, app, org, p, ticket)
}

// waitForTicket polls a connect ticket until it settles; ctx carries the
// caller's deadline and Ctrl-C. "pending" and "connecting" both mean keep
// waiting.
func waitForTicket(ctx context.Context, cmd *cobra.Command, app *App, org string, p *portal.CloudProvider, ticket string) error {
	// The deadline or Ctrl-C can land mid-request, so the HTTP call fails
	// with its own wrapped context error rather than the select below ever
	// seeing ctx.Done(); both are reported the same way.
	ended := func() error {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("timed out waiting to connect %s: %w", p.Label, ctx.Err())
		}
		return fmt.Errorf("cancelled connecting %s", p.Label)
	}

	retrier := &pollRetrier{errw: cmd.ErrOrStderr()}
	ticker := time.NewTicker(ticketPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ended()
		case <-ticker.C:
			t, err := app.Portal().CloudConnectTicket(ctx, org, ticket)
			switch {
			case err != nil && ctx.Err() != nil:
				return ended()
			case err != nil && retrier.retry(err):
				continue
			case err != nil:
				return err
			}
			retrier.ok()
			switch t.Status {
			case "done":
				if t.Account == nil {
					return app.Renderer().Message("Connected %s.", p.Label)
				}
				if app.Global.Output == render.JSON {
					return app.Renderer().Render(t.Account)
				}
				return app.Renderer().Message("Connected %s as %q.", p.Label, t.Account.Label)
			case "failed":
				if t.Error != "" {
					return errors.New(t.Error)
				}
				return fmt.Errorf("connecting %s failed", p.Label)
			}
		}
	}
}

// connectCloudAPIKey connects an API-key account, or replaces the key of the
// account accountRef names, which keeps its id and the clusters on it.
func connectCloudAPIKey(cmd *cobra.Command, app *App, org string, p *portal.CloudProvider, label, accountRef string, stdinKey bool) error {
	var accountID string
	if accountRef != "" {
		account, err := deploy.ResolveCloudAccount(cmd.Context(), app.Portal(), org, accountRef)
		if err != nil {
			return err
		}
		if account.Provider != p.Name {
			return fmt.Errorf("cloud account %q is a %s account, not %s", account.Label, account.Provider, p.Label)
		}
		accountID = account.ID
	}
	apiKey, err := readCloudAPIKey(cmd, p, stdinKey)
	if err != nil {
		return err
	}
	if apiKey == "" {
		return errors.New("api key is empty")
	}
	account, err := app.Portal().ConnectCloudAPIKey(cmd.Context(), org, p.Name, label, apiKey, accountID)
	if err != nil {
		return err
	}
	return reportConnected(cmd, app, p, account)
}

// readCloudAPIKey never lets the key touch the terminal's scrollback: on a
// terminal it is a hidden prompt (even under --api-key-stdin, since a
// terminal is not a pipe), otherwise it is read from stdin under
// --api-key-stdin. Neither is available, it says so instead of guessing.
func readCloudAPIKey(cmd *cobra.Command, p *portal.CloudProvider, stdinKey bool) (string, error) {
	if in, ok := cmd.InOrStdin().(*os.File); ok && term.IsTerminal(int(in.Fd())) {
		errw := cmd.ErrOrStderr()
		if p.KeyDocsURL != "" {
			fmt.Fprintf(errw, "Create a %s API key at %s\n", p.Label, p.KeyDocsURL)
		}
		fmt.Fprintf(errw, "%s API key: ", p.Label)
		data, err := term.ReadPassword(int(in.Fd()))
		fmt.Fprintln(errw)
		return strings.TrimSpace(string(data)), err
	}
	if !stdinKey {
		return "", errors.New("pass --api-key-stdin")
	}
	line, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	if err != nil && line == "" {
		if errors.Is(err, io.EOF) {
			return "", nil
		}
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func newCloudRegionsCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "regions <account>",
		Short: "List the regions available to a cloud account",
		Args:  cobra.ExactArgs(1),
		RunE: cloudRunE(app, func(cmd *cobra.Command, org string, args []string) error {
			account, err := deploy.ResolveCloudAccount(cmd.Context(), app.Portal(), org, args[0])
			if err != nil {
				return err
			}
			regions, err := app.Portal().CloudRegions(cmd.Context(), org, account.ID)
			if err != nil {
				return err
			}
			return app.Renderer().Render(regions)
		}),
	}
}

// sizeRow is the table view of a portal.CloudSize. Memory, disk and both
// prices are pre-formatted strings rather than the raw numeric or pointer
// fields, so "no price" (a nil pointer) reads as the same "-" the renderer
// already uses for pointers, without also swallowing a genuinely zero one.
type sizeRow struct {
	Slug     string `table:"SLUG"`
	VCPU     int    `table:"VCPU"`
	Memory   string `table:"MEMORY"`
	Disk     string `table:"DISK"`
	Provider string `table:"PROVIDER"`
	GoShip   string `table:"GOSHIP"`
}

func newCloudSizesCmd(app *App) *cobra.Command {
	var region string
	cmd := &cobra.Command{
		Use:   "sizes <account> --region <slug>",
		Short: "List the machine sizes available to a cloud account, with prices",
		Args:  cobra.ExactArgs(1),
	}
	cmd.Flags().StringVar(&region, "region", "", "region slug (required, see `goship cloud regions`)")
	_ = cmd.MarkFlagRequired("region")

	cmd.RunE = cloudRunE(app, func(cmd *cobra.Command, org string, args []string) error {
		account, err := deploy.ResolveCloudAccount(cmd.Context(), app.Portal(), org, args[0])
		if err != nil {
			return err
		}
		sizes, err := app.Portal().CloudSizes(cmd.Context(), org, account.ID, region)
		if err != nil {
			return err
		}
		// JSON is for scripts: the raw numbers, not the table's display strings.
		if app.Global.Output == render.JSON {
			return app.Renderer().Render(sizes)
		}
		rows := make([]sizeRow, len(sizes))
		for i, s := range sizes {
			rows[i] = newSizeRow(s)
		}
		return app.Renderer().Render(rows)
	})
	return cmd
}

func newSizeRow(s portal.CloudSize) sizeRow {
	provider := "-"
	if s.PriceMonthly != nil {
		provider = fmt.Sprintf("%s %s/mo", currencySymbol(s.Currency), formatAmount(*s.PriceMonthly))
	}
	goship := "-"
	if s.Band != nil {
		goship = fmt.Sprintf("R$ %s/mo", formatCents(s.Band.PriceCents))
	}
	return sizeRow{
		Slug:     s.Slug,
		VCPU:     s.VCPU,
		Memory:   fmt.Sprintf("%d GB", s.MemoryMB/1024),
		Disk:     fmt.Sprintf("%d GB", s.DiskGB),
		Provider: provider,
		GoShip:   goship,
	}
}

func currencySymbol(currency string) string {
	switch c := strings.ToUpper(currency); c {
	case "USD":
		return "US$"
	case "EUR":
		return "€"
	default:
		return c
	}
}

// formatAmount shows decimals only when the price is not a whole number, so
// a catalog of "US$ 48/mo" and "US$ 39.90/mo" doesn't carry ".00" everywhere.
func formatAmount(v float64) string {
	if v == float64(int64(v)) {
		return fmt.Sprintf("%.0f", v)
	}
	return fmt.Sprintf("%.2f", v)
}

// formatCents renders integer cents as pt-BR currency digits: 9900 -> "99,00".
func formatCents(cents int) string {
	return fmt.Sprintf("%d,%02d", cents/100, cents%100)
}

func newCloudDisconnectCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "disconnect <account>",
		Short: "Disconnect a cloud account",
		Args:  cobra.ExactArgs(1),
		RunE: cloudRunE(app, func(cmd *cobra.Command, org string, args []string) error {
			account, err := deploy.ResolveCloudAccount(cmd.Context(), app.Portal(), org, args[0])
			if err != nil {
				return err
			}
			if err := confirm(cmd, app.Global.Yes, "Disconnect cloud account %q?", account.Label); err != nil {
				return err
			}
			if err := app.Portal().DeleteCloudAccount(cmd.Context(), org, account.ID); err != nil {
				return err
			}
			return app.Renderer().Message("Cloud account %s disconnected.", account.Label)
		}),
	}
}

// connectCloudAWS connects AWS. Flags win; in a terminal with no flag it
// walks the person through the role path (browser + pasted ARN) or, when
// this GoShip cannot assume roles, prompts for access keys.
func connectCloudAWS(cmd *cobra.Command, app *App, org string, p *portal.CloudProvider, label, roleARN string, keysStdin bool) error {
	errw := cmd.ErrOrStderr()
	roleARN = bareARN(roleARN)
	if roleARN != "" && keysStdin {
		return errors.New("pass --role-arn or --access-keys-stdin, not both")
	}

	connectRole := func(arn string) error {
		account, err := app.Portal().ConnectCloudAWSRole(cmd.Context(), org, label, arn)
		if err != nil {
			return err
		}
		return reportConnected(cmd, app, p, account)
	}
	connectKeys := func(id, secret string) error {
		account, err := app.Portal().ConnectCloudAWSKeys(cmd.Context(), org, label, id, secret)
		if err != nil {
			return err
		}
		return reportConnected(cmd, app, p, account)
	}

	switch {
	case roleARN != "":
		return connectRole(roleARN)
	case keysStdin:
		id, secret, err := readAccessKeys(cmd, true)
		if err != nil {
			return err
		}
		return connectKeys(id, secret)
	}

	if !stdinIsTTY(cmd) {
		return errors.New("pass --role-arn (the stack's RoleArn output) or --access-keys-stdin")
	}
	setup, err := app.Portal().CloudAWSSetup(cmd.Context(), org)
	if err != nil {
		return err
	}
	if setup != nil && setup.OneClick {
		// The stack names the account; the begin call takes no label.
		if label != "" {
			return errors.New("--label only works with --role-arn or --access-keys-stdin")
		}
		return connectCloudAWSOneClick(cmd, app, org, p, setup)
	}

	if setup == nil {
		fmt.Fprintln(errw, "IAM role connect is not available on this GoShip; using access keys.")
		id, secret, err := readAccessKeys(cmd, false)
		if err != nil {
			return err
		}
		return connectKeys(id, secret)
	}

	fmt.Fprintf(errw, "Opening the AWS console to create the GoShip role. If nothing opens, visit:\n\n  %s\n\n"+
		"External ID: %s\nGoShip account: %s\n\nCreate the stack, then paste its RoleArn output here.\n", setup.LaunchURL, setup.ExternalID, setup.GoShipAccountID)
	_ = openURL(setup.LaunchURL)
	fmt.Fprint(errw, "Role ARN: ")
	line, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	if err != nil && line == "" {
		return fmt.Errorf("reading the role ARN: %w", err)
	}
	arn := bareARN(line)
	if arn == "" {
		return errors.New("role ARN is empty")
	}
	return connectRole(arn)
}

var awsConnectTimeout = 30 * time.Minute

// connectCloudAWSOneClick opens the console with the GoShip stack prefilled
// and waits for the stack to report back — nothing to paste.
func connectCloudAWSOneClick(cmd *cobra.Command, app *App, org string, p *portal.CloudProvider, setup *portal.AWSSetup) error {
	ctx, stop := interruptible(cmd.Context())
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, awsConnectTimeout)
	defer cancel()

	launchURL, ticket, err := app.Portal().BeginCloudAWSConnect(ctx, org)
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "Opening the AWS console. If nothing opens, visit:\n\n  %s\n\n"+
		"Tick \"I acknowledge that AWS CloudFormation might create IAM resources with custom names\" and click Create stack.\n"+
		"The stack lives in Ohio (us-east-2); the role works in every region.\n"+
		"Your company blocks us-east-2? Create the stack in another region: %s\n"+
		"and run goship cloud connect aws --role-arn <RoleArn>.\n\n"+
		"Waiting for AWS (about a minute)…\n", launchURL, setup.LaunchURL)
	_ = openURL(launchURL)
	return waitForTicket(ctx, cmd, app, org, p, ticket)
}

// reportConnected prints the outcome the way the other connect paths do.
func reportConnected(cmd *cobra.Command, app *App, p *portal.CloudProvider, account *portal.CloudAccount) error {
	if app.Global.Output == render.JSON {
		return app.Renderer().Render(account)
	}
	return app.Renderer().Message("Connected %s as %q.", p.Label, account.Label)
}

// bareARN takes the ARN out of whatever was pasted: a bare ARN, or a whole
// "RoleArn  arn:aws:..." row copied from the stack's Outputs tab.
func bareARN(s string) string {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return ""
	}
	for _, f := range fields {
		if strings.HasPrefix(f, "arn:aws:iam::") {
			return f
		}
	}
	return fields[len(fields)-1]
}

// readAccessKeys reads the key id and the secret: hidden prompts on a
// terminal, else exactly two lines from stdin under --access-keys-stdin.
func readAccessKeys(cmd *cobra.Command, stdin bool) (id, secret string, err error) {
	if in, ok := cmd.InOrStdin().(*os.File); ok && term.IsTerminal(int(in.Fd())) {
		errw := cmd.ErrOrStderr()
		fmt.Fprint(errw, "AWS access key ID: ")
		idBytes, err := term.ReadPassword(int(in.Fd()))
		fmt.Fprintln(errw)
		if err != nil {
			return "", "", err
		}
		fmt.Fprint(errw, "AWS secret access key: ")
		secretBytes, err := term.ReadPassword(int(in.Fd()))
		fmt.Fprintln(errw)
		if err != nil {
			return "", "", err
		}
		id, secret = strings.TrimSpace(string(idBytes)), strings.TrimSpace(string(secretBytes))
	} else {
		if !stdin {
			return "", "", errors.New("pass --access-keys-stdin")
		}
		sc := bufio.NewScanner(cmd.InOrStdin())
		var lines []string
		for sc.Scan() && len(lines) < 2 {
			lines = append(lines, strings.TrimSpace(sc.Text()))
		}
		if len(lines) != 2 || lines[0] == "" || lines[1] == "" {
			return "", "", errors.New("expected two lines on stdin: the access key id, then the secret access key")
		}
		id, secret = lines[0], lines[1]
	}
	if id == "" || secret == "" {
		return "", "", errors.New("the access key id and the secret access key are both required")
	}
	return id, secret, nil
}

// connectCloudGCP connects a Google Cloud project. --project-number is the
// direct path for a project already set up. Otherwise it starts a ticket
// and gets the setup script run: here, with the person's own gcloud, or in
// Cloud Shell, and waits for the script to report back. kubernetes asks for
// the Kubernetes permissions too.
func connectCloudGCP(cmd *cobra.Command, app *App, org string, p *portal.CloudProvider, label, gcpProject, projectNumber string, kubernetes bool) error {
	if gcpProject != "" && projectNumber != "" {
		return errors.New("pass --gcp-project or --project-number, not both")
	}
	if gcpProject != "" && !gcpProjectID.MatchString(gcpProject) {
		return fmt.Errorf("%q is not a Google Cloud project id", gcpProject)
	}
	if projectNumber != "" {
		account, err := app.Portal().ConnectCloudGCP(cmd.Context(), org, label, projectNumber)
		if err != nil {
			return err
		}
		return reportConnected(cmd, app, p, account)
	}
	if !stdinIsTTY(cmd) {
		return errors.New("pass --project-number for a project already set up, or run this in a terminal")
	}
	// The project names the account; the guided flow takes no label.
	if label != "" {
		return errors.New("--label only works with --project-number")
	}

	ctx, stop := interruptible(cmd.Context())
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, gcpConnectTimeout)
	defer cancel()

	start, err := app.Portal().BeginCloudGCPConnect(ctx, org, kubernetes)
	if err != nil {
		return err
	}
	command := start.Command
	if gcpProject != "" {
		command += " --project " + gcpProject
	}
	if err := checkGCPSetupCommand(command, kubernetes); err != nil {
		return err
	}

	errw := cmd.ErrOrStderr()
	if kubernetes {
		fmt.Fprintf(errw, "This adds the Kubernetes permissions to GoShip's role. %s\n\n", deploy.GCPKubernetesScope)
	}
	if account := gcloudAccount(ctx); account != "" {
		fmt.Fprintf(errw, "GoShip's setup script creates, in your Google Cloud project, a workload identity pool that\n"+
			"trusts GoShip for this organization only, and two custom roles. No key is created or stored.\n\n  %s\n\n", command)
		if confirm(cmd, app.Global.Yes, "Run it now with gcloud as %s?", account) == nil {
			if err := runSetup(ctx, command, errw, errw); err != nil {
				return fmt.Errorf("the setup script failed: %w", err)
			}
			return waitForTicket(ctx, cmd, app, org, p, start.Ticket)
		}
	}
	fmt.Fprintf(errw, "Opening Cloud Shell. If nothing opens, visit:\n\n  %s\n\nRun this there:\n\n  %s\n\n"+
		"Waiting for Google Cloud (about a minute after the command finishes)…\n", start.ShellURL, command)
	_ = openURL(start.ShellURL)
	return waitForTicket(ctx, cmd, app, org, p, start.Ticket)
}

// cloudRunE is orgRunE for the commands that manage cloud accounts and
// database servers, which belong to the organization: a --project there is
// refused rather than ignored.
func cloudRunE(app *App, fn func(cmd *cobra.Command, org string, args []string) error) func(*cobra.Command, []string) error {
	return refuseProjectFlag(orgRunE(app, fn))
}

// refuseProjectFlag wraps an organization-level command's RunE. A script
// written before 0.5.0 passed its Google Cloud project id as --project, so a
// connect says where that went.
func refuseProjectFlag(run func(*cobra.Command, []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		if !cmd.Flags().Changed("project") {
			return run(cmd, args)
		}
		msg := "cloud accounts and database servers belong to the organization: drop --project"
		if cmd.Flags().Lookup("gcp-project") != nil {
			msg += " (the Google Cloud project id is --gcp-project)"
		}
		return errors.New(msg)
	}
}
