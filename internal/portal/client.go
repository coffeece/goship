package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Client struct {
	base    string
	token   string
	version string
	mcp     bool
	http    *http.Client
	trace   io.Writer
}

type Option func(*Client)

// WithTrace logs one line per request, for --verbose.
func WithTrace(w io.Writer) Option { return func(c *Client) { c.trace = w } }

// WithVersion reports the CLI's version to the API on every request.
func WithVersion(v string) Option { return func(c *Client) { c.version = v } }

// AsMCP names the client to the API as the MCP server instead of the CLI, so
// the API can tell an agent's calls from a person's at a terminal.
func AsMCP() Option { return func(c *Client) { c.mcp = true } }

func New(base, token string, opts ...Option) *Client {
	c := &Client{
		base:  strings.TrimRight(base, "/"),
		token: token,
		http:  &http.Client{Timeout: 60 * time.Second},
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// DashboardURL is the web dashboard's address: the API base without its
// leading "api." host label.
func (c *Client) DashboardURL() string {
	u, err := url.Parse(c.base)
	if err != nil || !strings.HasPrefix(u.Host, "api.") {
		return c.base
	}
	u.Host = strings.TrimPrefix(u.Host, "api.")
	return strings.TrimRight(u.String(), "/")
}

// Error is a non-2xx response from the API.
type Error struct {
	Status  int
	Message string
	Code    string
}

func (e *Error) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("goship api: %s", http.StatusText(e.Status))
	}
	return e.Message
}

// ErrorCode is the API's code for err: the code of an *Error or an
// *OperationError in its chain, or "" for a failure the API did not name
// (one that never reached it, or an API from before codes).
func ErrorCode(err error) string {
	if apiErr, ok := errors.AsType[*Error](err); ok {
		return apiErr.Code
	}
	if opErr, ok := errors.AsType[*OperationError](err); ok {
		return opErr.Code
	}
	return ""
}

func IsNotFound(err error) bool {
	var apiErr *Error
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound
}

func IsUnauthorized(err error) bool {
	var apiErr *Error
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusUnauthorized
}

func IsForbidden(err error) bool {
	var apiErr *Error
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusForbidden
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	return c.do(ctx, http.MethodGet, path, nil, out)
}

func (c *Client) post(ctx context.Context, path string, body, out any) error {
	return c.do(ctx, http.MethodPost, path, body, out)
}

func (c *Client) put(ctx context.Context, path string, body, out any) error {
	return c.do(ctx, http.MethodPut, path, body, out)
}

func (c *Client) patch(ctx context.Context, path string, body, out any) error {
	return c.do(ctx, http.MethodPatch, path, body, out)
}

func (c *Client) delete(ctx context.Context, path string, body any) error {
	return c.do(ctx, http.MethodDelete, path, body, nil)
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.base+"/api/v1"+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.send(c.http, req)
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck

	if out == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// send sends req with what every request carries and turns an error status
// into an *Error. The caller closes the body of a response it returns.
func (c *Client) send(h *http.Client, req *http.Request) (*http.Response, error) {
	c.decorate(req)
	resp, err := h.Do(req) //nolint:gosec // G704: the host is the API the user configured
	if err != nil {
		return nil, err
	}
	if c.trace != nil {
		fmt.Fprintf(c.trace, "%s %s → %s\n", req.Method, req.URL.Path, resp.Status)
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close() //nolint:errcheck
		return nil, decodeError(resp)
	}
	return resp, nil
}

// decorate adds what every request carries: the credential, and the CLI's
// version so the API can tell an outdated binary to upgrade.
func (c *Client) decorate(req *http.Request) {
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if c.version != "" {
		name := "goship"
		if c.mcp {
			name = "goship-mcp"
		}
		req.Header.Set("User-Agent", name+"/"+c.version)
		req.Header.Set("X-Goship-Version", c.version)
	}
}

func decodeError(resp *http.Response) error {
	var payload struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	_ = json.Unmarshal(data, &payload)

	if payload.Error == "" && len(data) > 0 && len(data) < 200 {
		payload.Error = strings.TrimSpace(string(data))
	}
	return &Error{Status: resp.StatusCode, Message: payload.Error, Code: payload.Code}
}

func esc(s string) string { return url.PathEscape(s) }

// orgPath is an API path under an organization; rest starts with a slash.
func orgPath(org, rest string) string { return "/orgs/" + esc(org) + rest }

// projectPath is an API path under one of the organization's projects.
func projectPath(org, project, rest string) string {
	return orgPath(org, "/projects/"+esc(project)+rest)
}

// envPath is an API path under one of the project's environments: the
// resources a project holds (apps, databases, volumes, plans) live there.
func envPath(org, project, env, rest string) string {
	return projectPath(org, project, "/environments/"+esc(env)+rest)
}

// clustersPath is an API path under the organization's clusters.
func clustersPath(org, rest string) string { return orgPath(org, "/clusters"+rest) }

// appPath is an API path under one of the environment's apps.
func appPath(org, project, env, app string) string {
	return envPath(org, project, env, "/apps/"+esc(app))
}
