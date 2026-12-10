package mcptools

import (
	"context"

	"github.com/coffeece/goship/internal/portal"
)

type TokenList struct {
	Tokens []portal.APIToken `json:"tokens"`
}

type CreateTokenArgs struct {
	Name          string `json:"name" jsonschema:"what the token is for, e.g. ci"`
	ExpiresInDays int    `json:"expires_in_days,omitempty" jsonschema:"days until it expires; 0 for never"`
}

type TokenIDArg struct {
	ID string `json:"id" jsonschema:"token id from goship_list_api_tokens"`
}

type DeployTokenList struct {
	Tokens []portal.DeployToken `json:"tokens"`
}

type ListDeployTokensArgs struct {
	OrgArg
	Project string `json:"project,omitempty" jsonschema:"only the tokens confined to this project; a project admin who is not an organization admin must pass it"`
}

type CreateDeployTokenArgs struct {
	OrgArg
	Name          string `json:"name" jsonschema:"what the token is for, e.g. github-actions"`
	Project       string `json:"project,omitempty" jsonschema:"project slug to confine the token to; empty reaches every project"`
	Environment   string `json:"environment,omitempty" jsonschema:"environment slug to confine the token to; empty reaches every environment"`
	ExpiresInDays int    `json:"expires_in_days,omitempty" jsonschema:"days until it expires; 0 for never"`
}

type DeployTokenIDArg struct {
	OrgArg
	ID string `json:"id" jsonschema:"token id from goship_list_deploy_tokens"`
}

func (r *registry) tokens() {
	orgless(r, "goship_list_api_tokens", "List the user's API tokens (for CI and scripts), without their secrets.", read,
		func(ctx context.Context, c *portal.Client, _ struct{}) (TokenList, error) {
			t, err := c.APITokens(ctx)
			return TokenList{Tokens: t}, err
		})
	orgless(r, "goship_create_api_token", "Create an API token. The secret is returned once, here only; it is used as GOSHIP_TOKEN or a Bearer header.", write,
		func(ctx context.Context, c *portal.Client, in CreateTokenArgs) (*portal.APIToken, error) {
			return c.CreateAPIToken(ctx, in.Name, in.ExpiresInDays)
		})
	orgless(r, "goship_revoke_api_token", "Revoke an API token so it stops working everywhere.", destructive,
		func(ctx context.Context, c *portal.Client, in TokenIDArg) (Message, error) {
			if err := c.RevokeAPIToken(ctx, in.ID); err != nil {
				return Message{}, err
			}
			return msgf("Token revoked.")
		})
	orgTool(r, "goship_list_deploy_tokens", "List an organization's deploy tokens (credentials for CI that belong to the organization, not to a person), with the project and environment each is confined to, without their secrets.", read,
		func(ctx context.Context, c *portal.Client, org string, in ListDeployTokensArgs) (DeployTokenList, error) {
			t, err := c.DeployTokens(ctx, org, in.Project)
			return DeployTokenList{Tokens: t}, err
		})
	orgTool(r, "goship_create_deploy_token", "Create a deploy token for a pipeline: it can read apps, deploy, roll back, restart, manage env vars and run commands inside the project and environment it is confined to, and nothing else (it cannot create an app). Prefer it to goship_create_api_token for CI. The secret is returned once, here only; it is used as GOSHIP_TOKEN.", write,
		func(ctx context.Context, c *portal.Client, org string, in CreateDeployTokenArgs) (*portal.DeployToken, error) {
			return c.CreateDeployToken(ctx, org, in.Name, in.Project, in.Environment, in.ExpiresInDays)
		})
	orgTool(r, "goship_revoke_deploy_token", "Revoke a deploy token so the pipelines using it stop working.", destructive,
		func(ctx context.Context, c *portal.Client, org string, in DeployTokenIDArg) (Message, error) {
			if err := c.RevokeDeployToken(ctx, org, in.ID); err != nil {
				return Message{}, err
			}
			return msgf("Deploy token revoked.")
		})
}
