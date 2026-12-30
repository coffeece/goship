# goship

CLI for [GoShip](https://goship.sh) — deploy and operate apps, databases and
your own clusters.

```sh
$ goship deploy
Deploying api · go
Deploying to acme/web/development

  ✓ Create        go, detected from go.mod, plan Free   0.4s
  ✓ Environment   3 variables                           0.2s
  ✓ Upload        48.2 KB                               0.3s
  ✓ Build         image v1                              41s
  ✓ Release       1/1 units healthy                     9.8s
  ✓ Route                                               0.4s

  → https://api.apps.goship.sh   v1 · 53s
```

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/coffeece/goship/main/install.sh | sh
```

It picks the latest release for your OS and architecture, verifies the
checksum and installs to `/usr/local/bin` (or `~/.local/bin` when that is not
writable). `GOSHIP_VERSION=v0.3.0` pins a release and `GOSHIP_INSTALL_DIR`
picks the directory. Windows: download the zip from the
[releases page](https://github.com/coffeece/goship/releases/latest). With a
Go toolchain, `go install github.com/coffeece/goship/cmd/goship@latest` works
too.

## Getting started

```sh
goship login                    # opens the browser; one login covers every command
goship org use acme             # pick the organization to work in
goship project use web          # and the project, when the organization has several
goship environment use staging  # and the environment, when it is not the default
goship deploy                   # create + configure + deploy the current directory
```

`goship deploy` needs no configuration. The app is named after the directory,
its platform is inferred from the files present (`go.mod`, `pyproject.toml`,
`requirements.txt`, `package.json`, `index.html`), and it is created on the
first deploy — the output says what it inferred:

```
  ✓ Create        go, detected from go.mod, plan Free   0.4s
```

A plan is only chosen for you when it is free. If your organization has no free
grant, the command stops and shows what the options cost — `goship plans` lists
them — rather than spending your money on a guess.

With no platform marker but a `Dockerfile` (or `Containerfile`) present, the
container file builds the image instead:

```
Building widget from Dockerfile.
```

Such an app is created with no platform at all; the image the container file
builds is the whole definition. A project with both a marker and a Dockerfile is
built by its platform — a Go service that ships a Dockerfile is still a Go
service. Pass `--dockerfile` to override that.

Flags override the rest too:

```sh
goship deploy --platform python --plan app-small-sandboxed
```

A `goship.yml` in the directory is an optional shortcut for the same values, so
you stop retyping them. `goship init` writes one, filling in what it can work
out from the directory and leaving the rest for you:

```yaml
app: api
org: acme
platform: go
plan: app-small-sandboxed
env:
  LOG_LEVEL: info
```

`org` pins the organization for the whole project, so a repo always deploys to
the same place regardless of what `goship org use` last selected; `project`
does the same for the project inside it, and `environment` for the environment
(see below). They apply to every command run inside the directory, not only
`deploy`. `--org`, `--project` and `--environment` still win. A `node:` key
from an older `goship.yml` is ignored, with a warning.

Flags beat the file; the file beats what is inferred. Secrets belong in a
dotenv file instead, applied as private variables:

```sh
goship deploy --env-file .env
```

## Environments and clusters

Every project exists in each of your organization's environments. An
organization starts with three: `development` (the default), `staging` and
`production`, and can add more. Development is the usual place to deploy first;
staging is opt-in and stays disabled until an organization admin enables it
(`goship environment enable staging`, or Infrastructure → Environments in the
dashboard).
A disabled environment refuses new apps, databases and volumes, and the CLI
prints the API's refusal as is. An environment is where its apps run — on
GoShip's shared cluster where the organization has it, or on a cluster of your
own (a machine you run, or one GoShip creates on your cloud account) — so
staging can live on different hardware without becoming a second project.

```
$ goship environments
SLUG          NAME          CLUSTER    DEFAULT   ENABLED
development   Development   goship     true      true
staging       Staging       goship     false     false
production    Production    goship     false     true
qa            QA            acme-vps   false     true
```

```sh
goship environment enable staging                      # opt in to staging (organization admin)
goship environment disable staging                     # refused for the default or one in use
goship environment create qa --cluster acme-vps        # every project of the organization gets it
goship deploy --environment qa                         # deploy there once
goship environment use qa                              # or make it this project's default
```

A command that acts on a project picks its environment, in order, from
`--environment`, `environment:` in the `goship.yml` of the working directory
(only when that file names no `org` or `project`, or the same ones as the
command's), `GOSHIP_ENVIRONMENT`, what `goship environment use` saved for the
project, and finally the organization's default (development unless changed).
`goship deploy` and `goship app create` say where they act before they create
anything (`Deploying to acme/web/staging`, `Creating api in acme/web/staging`).
`goship app create` prints the app's address, which is the app's from then on
and starts answering at its first deploy.
If nothing chose an environment
and the organization's default cannot be read, commands that create or change
something stop and ask for `--environment`; listings and `goship app info` use
development and say so on stderr. `goship init` writes `environment:` into
`goship.yml` only when the one selected is not the organization's default.

Plans come from the environment's cluster. On GoShip's shared cluster, where
the organization has it, they carry a price; on a cluster of your own they are
sizes, nothing there is billed by plan, and the cluster decides which are
available and which applies when you name none:

```
$ goship plans
SLUG                    NAME    CPU   MEMORY   PRICE
app-micro-sandboxed     Micro   200   256      R$ 9.90/mo
app-small-sandboxed     Small   500   512      R$ 19.90/mo
```

During an invited trial, apps and databases on GoShip's cluster need no card
within the trial's allowance; `goship app create`, `goship app plan`,
`goship deploy` and `goship db create` say when billing starts.

`goship plans --kind database` lists database plans. Clusters belong to the
organization, and there are two ways to add one: a server you already have, or
a new machine on a connected cloud account.

```sh
goship cluster create prod-1 --server                                              # a server you already have: run the command it prints there
goship cluster create prod-1 --cloud my-account --region <region> --size <size>    # a new machine on a connected cloud account
goship cluster create prod-1 --server --environment development,production         # and run those environments on it once it is active
```

`--server` needs no address and no key. It prints one command to run on the
server, valid for one server until the time it gives, and the ports to open at
your provider's firewall:

```
$ goship cluster create prod-1 --server
Creating cluster prod-1 on your server

Run this on your server:

  curl -fsSL https://goship.sh/install/<code> | sudo sh

Valid until 15:04 UTC, for one server.
Open at your provider's firewall: 22, 6443, 20443 and 20500 to 198.51.100.7; 80 and 443 to everyone.
If your server's public address is not the one it reaches the internet from: curl -fsSL https://goship.sh/install/<code> | sudo sh -s -- --ip <address>

→ Waiting for your server
```

Once the server runs it, GoShip installs in stages (Checking the server,
Installing Kubernetes, Installing the build service, Testing the connection,
Registering with GoShip, Measuring capacity) and the command follows them.
If the server fails its checks, `goship cluster info prod-1` says why; fix it
and run the same command again. A failed installation is tried again with
`goship cluster retry prod-1`, from the stage that failed, and
`goship cluster command prod-1` gives a new command (the previous one stops
working). `goship cluster info prod-1 --details` prints what the server printed.
For automation, `--host <address> --ssh-key <path>` connects a server over SSH
with a key you pass instead.

A cloud account is DigitalOcean, AWS or Google Cloud (`goship cloud connect
<provider>`). Hetzner Cloud and Latitude.sh are coming soon, and so is
connecting a Kubernetes cluster you already run.

`goship clusters` lists them, and `goship cluster info|retry|command|sizes|resize|scale|rm` manage
one. A cluster you create is billed monthly by size; apps on it are not billed
by plan. Cloud accounts (`goship cloud`) and database servers (`goship db server`)
belong to the organization too: they take no project.

## Commands

| | |
|---|---|
| `goship apps\|dbs\|volumes [-A]` | list in the current project and environment; `--all`, or nothing selected, spans every environment of every project as `org/project/environment` (`-o json` is an object keyed the same way) |
| `goship domains [-A]` | list the organization's domains |
| `goship app create\|info\|rm\|start\|stop\|restart\|scale\|plan\|visibility\|access` | manage one app |
| `goship app access list\|add\|reset\|rm\|token <app>` | who can open a private app |
| `goship app visibility <app> public\|private\|internal` | `internal` takes the public address away (a worker); `app create --internal` starts without one |
| `goship init [dir]` | write a `goship.yml` with what it can work out |
| `goship deploy [dir]` | create if needed, apply env, deploy |
| `goship logs -a api [-f]` | stream logs |
| `goship run -a api -- <cmd>` | run a command in the app's containers |
| `goship shell -a api` | shell into a unit |
| `goship env list\|set\|unset -a api` | environment variables |
| `goship db create [--server <server>] [--size-limit <size>]\|size-limit\|info\|users\|user-add\|extensions\|extension-add\|extension-rm\|backups\|backup-download\|restore\|bind\|unbind\|rm` | managed PostgreSQL; `--server` places it on your own server (no plan needed) or, as `--server goship`, on GoShip's PostgreSQL (plan needed), and `size-limit` caps its size; `extension-add` turns on PostGIS, pg_trgm and friends; `backups`, `backup-download` and `restore` are described under Backups |
| `goship db server list\|create\|tiers\|rename\|disk-limit\|retry\|delete` | PostgreSQL servers in your own Google Cloud project, shared by the organization's projects and unbilled by GoShip; `rename` changes the name GoShip shows, not the Cloud SQL instance; `disk-limit` caps disk growth (`create --disk-limit`); `delete --force` forgets one GoShip can no longer reach |
| `goship domain add\|rm\|register\|verify` | custom domains and TLS |
| `goship webhooks [-A]` / `goship webhook add\|events\|ping\|deliveries\|rm` | URLs told about deploys and app events, for the owner and admins: `add <url> --event deploy.failed` (or `--event all`) prints the signing secret once; `ping <id>` sends a test event and `deliveries <id>` shows how each one went (MCP: `goship_list_webhooks`, `goship_create_webhook`, `goship_ping_webhook`, `goship_list_webhook_deliveries`, `goship_delete_webhook`) |
| `goship volume create\|info\|bind\|unbind\|rm` | persistent disks, on a cluster of your own |
| `goship environments` / `goship environment use\|create\|enable\|disable\|rm <slug>` | list the organization's environments, the cluster each runs on and whether it is enabled / choose one for this project / add one for every project (`--cluster`, `--db-server`) / allow or stop new work in one (staging starts disabled) / delete one nothing is left in |
| `goship clusters [-A]` | list the clusters the organization can use: its own and, where the organization has it, GoShip's shared one; `--all` spans every organization you belong to |
| `goship cluster create\|info\|retry\|command\|sizes\|resize\|scale\|rm` | your own clusters: `create --server` prints one command to run on a server you already have, `create --cloud --region --size` provisions a machine on a connected cloud, `create --cloud --kubernetes --region <zone> --size --nodes <n> [--max-nodes <m>]` creates a Kubernetes cluster the provider runs in your account (Google Cloud; `--max-nodes` lets it add nodes up to that many), and `create --host --ssh-key` connects a server over SSH (for automation); `--environment <slug>` (repeatable) points existing environments at the new cluster (left out: the ones with no working cluster); `info` (or `show`) says why a cluster failed, with `--details` what its server printed; `retry` tries a failed installation again from the stage that failed; `command` gives a new command to run on the server (the previous one stops working); `resize` changes the size of one GoShip created; `scale` changes a Kubernetes cluster's `--nodes`, `--max-nodes` (0 keeps the count fixed) or `--size` (the machine type; apps restart once); `rm` of a Kubernetes cluster deletes it in your cloud account, with its load balancer and disks (`--destroy-server` with `--yes`) |
| `goship cloud providers\|connect\|list\|regions\|sizes\|kubernetes\|disconnect` | the cloud accounts your clusters and database servers run on, shared by the whole organization: DigitalOcean, AWS and Google Cloud (Hetzner Cloud and Latitude.sh are coming soon) — AWS connects with `--role-arn` or `--access-keys-stdin`; `connect <provider> --account <id>` replaces the key of an API-key account already connected, in place; `connect gcp --kubernetes` also gives GoShip's role the Kubernetes permissions that `cluster create --kubernetes` needs (through Google's API GoShip changes and deletes only the clusters named `goship-…`; inside a cluster Google cannot limit access by name, so the permissions hold in every Kubernetes cluster of the project); `kubernetes <account> [--region <zone>]` lists the zones, and for a zone the machine types, version and provider costs, for `cluster create --kubernetes` (or how to update the connection first); with `--size <type> --nodes <n> [--max-nodes <m>]` it also gives GoShip's monthly band and the one the cluster can reach (GoShip bills the highest band a cluster reaches in a billing period, even after it shrinks) |
| `goship plans [--kind app\|database]` | what you can choose in the environment: priced on GoShip's cluster where the organization has it, sizes on your own |
| `goship releases` / `goship rollback` | deploy history |
| `goship releases log [version]` | what a deploy or rollback wrote, e.g. to see why it failed, with a Timings block of how long each phase took (build, release, route) |
| `goship orgs` / `goship org use <slug>` | list orgs / choose one |
| `goship projects` (or `project list`) / `goship project use\|create <slug>` | list the org's projects / choose one / create one |
| `goship project environments` | list the project's environments: the cluster the project runs on in each, what it holds there and where its apps answer. On a cluster of your own a project's apps share one domain per environment (`<app>.<code>.apps.goship.sh`), which exists from the project's first app there; on GoShip's shared cluster every app has an address of its own (MCP: `goship_list_project_environments`) |
| `goship project domain list\|add\|rm\|set\|unset\|apply` | attach domains to the project and choose, per environment (`--environment`), whether new apps get `<app>[.<subdomain>].<domain>` (`set <domain> --subdomain stg`); each rule needs one wildcard DNS record, which `list` and `set` print; `apply` attaches the host to every app of the environment that has no host under the rule's suffix; `goship app create --no-domain` attaches no custom domain at all, even when the project or organization has a default (MCP: `goship_list_project_domains`, `goship_add_project_domain`, `goship_remove_project_domain`, `goship_set_project_domain_environment`, `goship_unset_project_domain_environment`, `goship_apply_project_domain`) |
| `goship tokens` / `goship token create\|rm` | list / manage your personal API tokens |
| `goship tokens --deploy` / `goship token create\|rm --deploy [--project] [--environment]` | list / manage the org's deploy tokens: credentials for CI that can only deploy, within one project or environment (MCP: `goship_list_deploy_tokens`, `goship_create_deploy_token`, `goship_revoke_deploy_token`) |
| `goship mcp` | serve all of the above to an AI agent over MCP (see below) |

Run `goship <command> --help` for flags.

Backups: a database on GoShip's PostgreSQL is backed up once a day and the backups are kept 7 days (a database on your own server answers with a pointer to point-in-time recovery). `goship db backups <name>` lists them, or `--removed` lists the databases removed in the last 7 days. `goship db restore <name> --backup <id> --name <new>` always creates a new database, billed like any other, and never touches the original; it waits until the restore ends unless you pass `--no-wait`. `goship db backup-download <name> <id>` saves a `pg_dump` custom-format file (`--file -` writes to stdout; it will not overwrite a file without `--force`) that you restore with `pg_restore --no-owner -d <connection string> <file>`. There are no MCP tools for backups yet, so agents use the CLI.

## Upgrading to 0.16.0

- With no environment chosen, the CLI falls back to `development`, the new
  default environment.
- `goship environments` shows an `ENABLED` column, and `goship environment
  enable|disable <slug>` (MCP: `goship_enable_environment`,
  `goship_disable_environment`) turns an environment on or off.
- Staging is opt-in: enable it with `goship environment enable staging` before
  creating anything there.
- If your organization's apps moved to development, change or remove a saved
  `production` selection: `environment:` in `goship.yml`,
  `goship environment use`, or `GOSHIP_ENVIRONMENT`.

## Upgrading to 0.14.0

Apps, databases and volumes now live in an environment of a project, and your
own machines are managed as clusters that environments run on.

- `goship node …` and `goship nodes` are now `goship cluster …` and
  `goship clusters`. The old names print a pointer to the new ones on stderr
  and exit with status 2. `cluster create` takes `--cloud` (with `--region` and
  `--size`) or `--host` (with `--ssh-key`), plus an optional repeatable
  `--environment <slug>` that points existing environments at the new cluster.
- `--node` is gone from every command, and so is `node:` in `goship.yml` (it is
  ignored, with a warning). The environment decides where an app runs: choose
  it with `--environment`, `environment:` in `goship.yml`, `GOSHIP_ENVIRONMENT`
  or `goship environment use <slug>`; with none chosen it is the organization's
  default. To run an environment on one of your clusters, create it with
  `goship environment create <slug> --cluster <cluster>`.
- `goship plans --node` is gone; `goship plans --kind app|database` lists the
  plans of the environment (`db` is accepted for `database`).
- `goship cloud move` is gone: cloud accounts belong to the organization.
  `goship cloud connect <provider> --account <id>` reconnects an API-key
  account in place, keeping its clusters. `goship cloud` and `goship db server`
  take no project.
- `-A` on `apps`, `dbs` and `volumes` lists every environment of every project,
  and its `-o json` output is keyed by `org/project/environment` instead of
  `org/project`.
- MCP tools: the project tools take `environment`; the node and placement tools
  and `goship_move_cloud_account` are gone, replaced by
  `goship_list_environments`, `goship_create_environment`,
  `goship_delete_environment`, `goship_list_clusters`, `goship_get_cluster`,
  `goship_list_cluster_sizes`, `goship_create_cluster`,
  `goship_resize_cluster` and `goship_delete_cluster`. Update an installed
  Claude plugin to get the matching skill.

## Upgrading to 0.5.0

Organizations now hold projects, and apps, databases, nodes and volumes live in
a project.

- An organization with one project needs no change: the CLI picks it.
- With several, choose one with `goship project use <slug>`, `--project`,
  `GOSHIP_PROJECT` or `project:` in `goship.yml` (`goship init` writes it).
  `goship projects` lists them.
- `goship cloud connect gcp --project <id>` took the Google Cloud project id.
  `--project` now selects the GoShip project; the Google Cloud one is
  `--gcp-project`.
- `goship whoami` lists organizations, not teams.

## Scripting and agents

Every command that returns data takes `--output json`:

```sh
goship apps --output json | jq -r '.[] | select(.status=="running") | .name'
```

`GOSHIP_TOKEN` skips the login prompt and `--yes` skips confirmations, so the
CLI works unattended:

```sh
GOSHIP_TOKEN=$TOKEN goship app rm old-api --yes
```

Commands that stream — `deploy`, `logs`, `run`, `shell`, `rollback` — reject
`--output json` rather than pretend to support it. `cluster create` follows provisioning
progress instead (polls until the cluster is ready, for up to `--timeout`, 30 minutes by
default), unless `--no-wait` or `-o json` is passed. Ctrl-C stops following, not the
cluster: it keeps provisioning, and `goship cluster info <name>` shows where it got to.
With `--server`, a follow that reaches `--timeout` before the server has run the command
fails with `still waiting for the server`. `goship cluster retry` follows the same way.

`deploy` and `rollback` show their steps; when one fails, its whole output is
printed. `--verbose` (`-v`) shows the complete log as it arrives instead, and
works on every command (it also logs HTTP requests to stderr). Output that is
not a terminal gets one line per step, without colour or redraws.

## AI agents

An AI agent can operate GoShip for you: ask it to "deploy this to GoShip" and it
creates the app, sets the variables, deploys, reads the logs and returns the
URL. It does so through [MCP](https://modelcontextprotocol.io) tools, one for
each thing this CLI does (`goship_list_apps`, `goship_deploy`, `goship_logs`,
`goship_create_database`…), and it acts with your permissions.

| You use | How | Needs this CLI | Deploys a directory |
|---|---|---|---|
| Claude Code | the [plugin](#claude-code-plugin) | yes, the plugin installs it | yes |
| Cursor or another MCP client | [`goship mcp`](#other-mcp-clients) | yes | yes |
| claude.ai, Claude Desktop, mobile | the [hosted server](#hosted-mcp-server-claudeai-connector) | no | no, prebuilt images only |

The full guide, in Portuguese, is at <https://docs.goship.sh/agentes-ia/>:
[every tool](https://docs.goship.sh/agentes-ia/ferramentas/),
[day-to-day use](https://docs.goship.sh/agentes-ia/usando/) and
[troubleshooting](https://docs.goship.sh/agentes-ia/problemas/).

### Claude Code plugin

Inside Claude Code:

```
/plugin install goship --marketplace coffeece/goship
```

Restart Claude Code, open it in the project and run:

```
/goship:deploy
```

The plugin runs the `goship` on your machine. If the CLI is not installed, the
agent installs it with the [install script](#install) the first time (no
sudo), and if you are not logged in it runs `goship login`, which opens your
browser to approve. That first deploy goes through the CLI; reconnect the
`goship` server in `/mcp` (or restart Claude Code) afterwards and the tools
are there from then on. With the CLI already installed and logged in, `/mcp`
lists the `goship` server as connected right away, and asking "who am I on
GoShip?" answers with your user and organizations.

The agent reads the project and reports what it found (platform, port, health
check, secrets), makes only the changes GoShip needs, writes `goship.yaml` and
deploys. Name an environment to pick one (`/goship:deploy to staging`); with
none named the deploy goes to the organization's default. It asks before
choosing a paid plan.

What the plugin installs:

- the `goship` MCP server, which runs `goship mcp` with this machine's login;
- the `goship-deploy` skill, the steps the agent follows from a directory to a
  running URL (asking it to "ship this to GoShip" triggers it too);
- the `/goship:deploy [path]` command, a shortcut to that skill.

The tools come from the CLI and the skill from the plugin, so each updates on
its own. Restart Claude Code after either:

```sh
curl -fsSL https://raw.githubusercontent.com/coffeece/goship/main/install.sh | sh   # new tools
claude plugin marketplace update coffeece && claude plugin update goship@coffeece   # new skill
```

`claude plugin uninstall goship@coffeece` removes the plugin; the CLI and your
login stay.

### Other MCP clients

Any MCP client runs `goship mcp` as a stdio server, using the login this
machine already has (or `GOSHIP_TOKEN`):

```json
{ "mcpServers": { "goship": { "command": "goship", "args": ["mcp"] } } }
```

Cursor reads that from `~/.cursor/mcp.json` or a project's `.cursor/mcp.json`;
Claude Desktop from Settings > Developer > Edit Config. Claude Code without the
plugin: `claude mcp add goship -- goship mcp`. If a graphical client cannot find
`goship`, give the full path that `which goship` prints. These clients get the
tools but not the deploy skill or `/goship:deploy`.

### How the tools behave

Every tool is marked as a read, a write or destructive. The destructive ones
ask the agent to confirm with you first: every `goship_delete_*`,
`goship_revoke_api_token`, `goship_revoke_deploy_token`,
`goship_remove_project_domain`,
`goship_resize_cluster` (its apps are down for a few minutes),
`goship_scale_cluster` (a new machine type replaces the nodes and restarts the
apps; fewer nodes moves the apps that ran on them),
`goship_resize_database_server` and `goship_enable_database_server_pitr` (both
restart the database server). `login`, `cloud connect` and `shell` stay in the
terminal: they need a browser or a TTY. `goship_logs` never follows and returns
at most 1000 lines a call; `goship_run` is capped at 10 minutes.

Every tool that acts on an app, database or volume takes `org`, `project` and
`environment`. Left out, the local server uses what it has selected —
`goship mcp --environment <slug>`, the `goship.yml` of its directory,
`GOSHIP_ENVIRONMENT` or `goship environment use` — and then the organization's
default; `goship_deploy` reads `environment:` from the directory it deploys
before any of those. The project domain tools
(`goship_list_project_domains`…) take `org` and `project`, and name the
environment of a rule themselves. Environments, clusters, cloud accounts and database servers
belong to the organization (`goship_list_environments`, `goship_list_clusters`,
`goship_create_cluster`…) and take `org` only. A tool that deletes something
should be given `environment` explicitly. `goship_create_cluster` with
`server: true` adds a server you already have: the answer's `install.command`
is one command to run on it, and nothing asks for a key or a password.
`goship_retry_cluster` tries a failed installation again from the stage that
failed, and `goship_new_cluster_command` gives a new command (the previous one
stops working). `goship_create_cluster` with `kubernetes: true` creates a
Kubernetes cluster the provider runs in a connected Google Cloud account
(`goship_list_kubernetes_options` lists its zones and machine types and, given
a machine type and a node count, GoShip's monthly band), and
`goship_scale_cluster` changes its nodes; `goship_delete_cluster` removes one
only with `destroy_server: true`, since that deletes it in your account.

If the server does not connect, check that `goship version` works in the shell
the client was started from. "not logged in" means `goship login` has not been
run on this machine; "no organization selected" or "no project selected" means
you have several: run `goship org use <slug>` and `goship project use <slug>`,
or name them in the request. A failed tool call ends with a `code: <code>` line.

### Hosted MCP server (claude.ai connector)

For clients that cannot run a local process, GoShip hosts the same tools at:

```
https://mcp.goship.sh/mcp
```

It speaks Streamable HTTP and signs you in with your GoShip account over
OAuth, so there is no token to copy and nothing to install.

- **claude.ai** (also Claude Desktop and mobile): Customize > Connectors > Add
  custom connector, paste the URL, then sign in with GoShip when asked.
- **Claude Code**: `claude mcp add --transport http goship https://mcp.goship.sh/mcp`,
  then `/mcp` to sign in.

With no machine to read config from, there is no selected organization,
project or environment: tools use the only organization and project you have,
or ask for `org` and `project`, and the environment is the one you pass as
`environment`, else the organization's default.
Deploying a directory reads files on your machine, so there `goship_deploy`
only takes a prebuilt `image`; use the plugin or the local `goship mcp` to
deploy a directory. Everything else works the same.

GoShip runs that server; it builds its tools with the `mcpserver` package,
the same tools `goship mcp` serves. A new CLI release reaches it shortly after,
not at the same moment.

## Configuration

| | |
|---|---|
| `GOSHIP_API` | GoShip API base URL |
| `GOSHIP_ORG` | organization slug |
| `GOSHIP_PROJECT` | project slug |
| `GOSHIP_ENVIRONMENT` | environment slug |
| `GOSHIP_TOKEN` | bearer token |
| `GOSHIP_CONFIG` | config file path |

Defaults live in `~/.config/goship/config.json` (the API address, the token and
what `org use`, `project use` and `environment use` selected), written `0600`
because it holds a token. Flags beat environment variables, which beat the file. The
variables apply to the process that sets them and are never written to the
file, so a CI token stays in CI.

## Development

```sh
make build   # ./bin/goship
make check   # lint, race tests and govulncheck, as CI runs them
```

How the CLI is put together is in [docs/architecture.md](docs/architecture.md).
See [CONTRIBUTING.md](CONTRIBUTING.md) to send a change and
[SECURITY.md](SECURITY.md) to report a vulnerability.

## License

Apache 2.0. See [LICENSE](LICENSE).
