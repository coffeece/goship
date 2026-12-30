# MCP tool ↔ CLI command

| MCP tool | CLI |
|---|---|
| `goship_whoami` | `goship whoami` |
| `goship_list_orgs` | `goship orgs` |
| `goship_list_projects` | `goship projects` |
| `goship_list_apps` / `goship_get_app` | `goship apps` / `goship app info <name>` |
| `goship_create_app` | `goship app create <name> --platform go [--plan p] [--private\|--internal] [--no-domain]` |
| `goship_delete_app` | `goship app rm <name>` |
| `goship_start_app` / `_stop_app` / `_restart_app` | `goship app start\|stop\|restart <name>` |
| `goship_scale_app` | `goship app scale <name> --units N` |
| `goship_set_app_plan` | `goship app plan <name> <plan>` |
| `goship_set_app_visibility` | `goship app visibility <name> public\|private\|internal` |
| `goship_list_app_access` / `goship_add_app_access` / `goship_reset_app_access` / `goship_remove_app_access` | `goship app access list\|add\|reset\|rm <name> [user]` |
| `goship_get_app_access_token` (`reveal: true` for a usable token) / `goship_rotate_app_access_token` | `goship app access token <name> [--reveal\|--rotate]` |
| `goship_get_env` / `goship_set_env` / `goship_unset_env` | `goship env list\|set\|unset -a <app> [--no-restart]` |
| `goship_deploy` | `goship deploy [dir] [-a app] [--platform p] [--dockerfile f] [--image ref] [--plan p] [--env-file .env] [-m msg]` |
| `goship_list_releases` / `goship_rollback` | `goship releases -a <app>` / `goship rollback <version> -a <app>` |
| `goship_get_release_log` | `goship releases log [version] -a <app>` (also prints a Timings block; the tool returns `phases`, seconds per phase) |
| `goship_logs` | `goship logs -a <app> [-l N] [--source web]` |
| `goship_run` | `goship run -a <app> [--once] [--isolated] -- <cmd>` |
| `goship_list_databases` / `goship_get_database` / `goship_database_stats` | `goship dbs` / `goship db info <name>` / `goship db info <name>` (prints the stats too) |
| `goship_create_database` / `goship_delete_database` | `goship db create <name> --plan db-micro` (GoShip; `--server goship` or the tool's `server: goship` names GoShip's PostgreSQL outright) or `goship db create <name> --server s [--size-limit 2GB]` (own server, no plan) / `goship db rm <name>` |
| `goship_list_database_servers` / `goship_list_database_server_tiers` | `goship db server list` / `goship db server tiers` |
| `goship_create_database_server` / `goship_retry_database_server` / `goship_delete_database_server` | `goship db server create --account a --region r [--environment e] [--tier t] [--name n] [--disk-limit GB\|none]` / `goship db server retry <s>` / `goship db server delete <s> [--force]` |
| `goship_bind_database_server` / `goship_enable_database_server_pitr` | `goship db server bind <s> --environment e` / `goship db server pitr <s> [--yes]` |
| `goship_list_database_server_sizes` / `goship_resize_database_server` | `goship db server sizes <s>` / `goship db server resize <s> --tier t [--yes]` |
| `goship_rename_database_server` | `goship db server rename <s> <new-name>` |
| `goship_set_database_size_limit` / `goship_set_database_server_disk_limit` | `goship db size-limit <name> <size\|none>` / `goship db server disk-limit <s> <GB\|none>` |
| `goship_bind_database` / `goship_unbind_database` | `goship db bind\|unbind <name> -a <app>` |
| `goship_list_database_users` / `goship_create_database_user` | `goship db users <name>` / `goship db user-add <name> <user>` |
| `goship_list_database_extensions` / `goship_enable_database_extension` / `goship_disable_database_extension` | `goship db extensions <name>` / `goship db extension-add <name> <ext>` / `goship db extension-rm <name> <ext>` |
| `goship_list_domains` / `goship_register_domain` / `goship_verify_domain` / `goship_delete_domain` | `goship domains` / `goship domain register\|verify\|rm` |
| `goship_add_app_domain` / `goship_remove_app_domain` | `goship domain add\|rm <domain> -a <app>` |
| `goship_list_webhooks` / `goship_create_webhook` / `goship_delete_webhook` | `goship webhooks` / `goship webhook add <url> --event e [--event e]...` (the signing secret is shown once) / `goship webhook rm <id>` |
| `goship_ping_webhook` / `goship_list_webhook_deliveries` | `goship webhook ping <id>` / `goship webhook deliveries <id> [-n 20]` |
| `goship_list_project_domains` / `goship_add_project_domain` / `goship_remove_project_domain` | `goship project domain list\|add\|rm [<domain>]` |
| `goship_set_project_domain_environment` / `goship_unset_project_domain_environment` | `goship project domain set <domain> --environment e [--subdomain s]` / `goship project domain unset <domain> --environment e` |
| `goship_apply_project_domain` | `goship project domain apply <domain> --environment e` |
| `goship_list_environments` | `goship environments` |
| `goship_list_project_environments` | `goship project environments` (per environment: the project's cluster, what it holds, and `apps_domain`, where its apps answer) |
| `goship_enable_environment` / `goship_disable_environment` | `goship environment enable <slug>` / `goship environment disable <slug>` (staging starts disabled; refusals are printed as the API wrote them) |
| `goship_create_environment` / `goship_delete_environment` | `goship environment create <slug> [--name n] [--cluster c] [--db-server s]` / `goship environment rm <slug>` |
| `goship_list_clusters` / `goship_get_cluster` | `goship clusters` / `goship cluster info <cluster> [--details]` (alias `show`; `--details` prints what the server printed) |
| `goship_create_cluster` | `goship cluster create <name> --server --no-wait` (a server the person has: prints the command to run on it and returns; follow with `goship cluster info <cluster>`), `--cloud a --region r --size s`, `--cloud a --kubernetes --region <zone> --size <machine type> --nodes n [--max-nodes m]` (a Kubernetes cluster the provider runs; the tool takes `kubernetes: true`, `nodes`, `max_nodes`), or `--host ip [--ssh-user u] [--port p] --ssh-key path` (automation that already holds a key; the tool takes `ssh_key` as contents), each with optional `[--environment slug]...` (the tool takes an `environments` array). Connecting a Kubernetes cluster is coming soon |
| `goship_retry_cluster` | `goship cluster retry <cluster> --no-wait` (a failed installation, from the stage that failed; follow with `goship cluster info <cluster>`) |
| `goship_new_cluster_command` | `goship cluster command <cluster>` (the previous command stops working) |
| `goship_list_kubernetes_options` | `goship cloud kubernetes <account> [--region <zone> [--size <type> --nodes <n> [--max-nodes <m>]]]` (the zones; with a zone, the machine types, the Kubernetes version and the provider's costs; with `--size` and `--nodes`, GoShip's band and the one `--max-nodes` can reach, the tool's `goship_band`; GoShip bills the highest band reached in the billing period; a connection that is not ready prints the update steps and exits 1, on Google Cloud `goship cloud connect gcp --kubernetes`; a non-empty `other_clusters` is printed first as a notice naming the project's clusters GoShip did not create) |
| `goship_list_cluster_sizes` / `goship_resize_cluster` | `goship cluster sizes <cluster>` / `goship cluster resize <cluster> --size <slug>` (a machine only; on `reconnect_required`, send the user to the dashboard link in the error) |
| `goship_scale_cluster` | `goship cluster scale <cluster> [--nodes n] [--max-nodes m] [--size <machine type>] --no-wait` (a Kubernetes cluster the provider runs only; `--max-nodes 0` fixes the count; `--size` replaces the nodes and restarts the apps once; the tool is destructive: confirm every change; follow with `goship cluster info <cluster>`) |
| `goship_delete_cluster` | `goship cluster rm <cluster> [--destroy-server]` (a Kubernetes cluster the provider runs is deleted in the customer's account: the command asks, `-y` needs `--destroy-server`, the tool `destroy_server: true`) |
| `goship_list_volumes` / `goship_get_volume` / `goship_create_volume` / `goship_bind_volume` / `goship_unbind_volume` / `goship_delete_volume` | `goship volumes` / `goship volume info\|create\|bind\|unbind\|rm` (volumes need an environment on a cluster of the organization's own) |
| `goship_list_plans` | `goship plans [--kind app\|database]` |
| `goship_list_cloud_accounts` / `_regions` / `_sizes` / `goship_delete_cloud_account` | `goship cloud list\|regions\|sizes\|disconnect` |
| `goship_list_api_tokens` / `goship_create_api_token` / `goship_revoke_api_token` | `goship tokens` / `goship token create\|rm` |
| `goship_list_deploy_tokens` / `goship_create_deploy_token` / `goship_revoke_deploy_token` | `goship tokens --deploy` / `goship token create\|rm --deploy [--project p] [--environment e]` |

`no_cluster` (409) on deploy, app create, plans or volume create: add a cluster
(`goship_create_cluster` / `goship cluster create`).
`account_needs_update` (409) on a Kubernetes cluster's create, scale or options
on Google Cloud: the CLI adds `Update the connection from the terminal: goship
cloud connect gcp --kubernetes`; the person runs it after agreeing to what the
permissions cover (SKILL.md).

Not tools, CLI only (they need a browser or a terminal): `goship login`,
`goship logout`, `goship cloud connect <provider>` (DigitalOcean, AWS, Google
Cloud; Hetzner Cloud and Latitude.sh are coming soon, and `--account <id>`
reconnects one of their accounts connected before, in place, keeping its
clusters; `goship cloud connect gcp --kubernetes` also gives GoShip's role the
Kubernetes permissions a Kubernetes cluster on Google Cloud needs, only after
the person agreed to what they cover), `goship shell`,
`goship environment use <slug>` (saved per organization and project; the local
MCP server reads it too).

Database backups are CLI only for now (no MCP tools): `goship db backups
[<name>] [--removed]` lists the daily backups (kept 7 days; `--removed` lists
databases removed in the last 7 days), `goship db backup-download [<name>]
<backup-id> [--removed <id>] [--file <path>|-] [--force]` writes a `pg_dump`
custom-format archive (restore with `pg_restore --no-owner -d <connection
string> <file>`; refuses to overwrite without `--force`), and `goship db
restore [<name>] --backup <id> --name <new> [--removed <id>] [--plan p]
[--to-environment e] [--no-wait] [--timeout 15m]` creates a new, billed
database and never touches the original. Only GoShip's PostgreSQL has them.

Scope. Tools that act on an app, a database or a volume (also plans,
releases, logs, env and `goship_add_app_domain`) act in one environment and
take `org`, `project` and `environment`; the CLI takes `--org`, `--project`
and `--environment`. Environments, clusters, cloud accounts, database servers
and registered domains belong to the organization and take `org` only. The
project domain tools act on the project: they take `org` and `project`, and the
rule tools an `environment` that is never defaulted.
`goship apps\|dbs\|volumes -A` lists every environment of every project (no
tool does that: call the list tool once per environment from
`goship_list_environments`).

Every data command takes `--output json`; `-y` answers confirmations.
