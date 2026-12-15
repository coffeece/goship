package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/coffeece/goship/internal/config"
	"github.com/spf13/cobra"
)

func stubAPI(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	isolateConfig(t)
	t.Setenv("GOSHIP_API", srv.URL)
	t.Setenv("GOSHIP_TOKEN", "")
}

func run(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	var out strings.Builder
	root := NewRoot("test")
	root.SetArgs(args)
	root.SetOut(&out)
	root.SetErr(&strings.Builder{})
	root.SetIn(strings.NewReader(stdin))

	err := root.Execute()
	return out.String(), err
}

// loginAPI is a portal that signs "gui@example.com" in and mints API tokens.
func loginAPI(t *testing.T, calls *[]string) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		*calls = append(*calls, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization"))
		switch {
		case r.URL.Path == "/api/v1/login":
			w.Write([]byte(`{"token":"jwt-123"}`)) //nolint:errcheck
		case r.URL.Path == "/api/v1/auth/tokens" && r.Method == http.MethodPost:
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body) //nolint:errcheck
			if name, _ := body["name"].(string); !strings.HasPrefix(name, "goship CLI") || body["expires_in_days"] != float64(sessionDays) {
				t.Errorf("token request = %v", body)
			}
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"id":"tok-1","token":"gsp_session"}`)) //nolint:errcheck
		case r.URL.Path == "/api/v1/auth/me":
			w.Write([]byte(`{"email":"gui@example.com","groups":["acme-atlas"]}`)) //nolint:errcheck
		case r.URL.Path == "/api/v1/orgs":
			w.Write([]byte(`[{"id":"1","slug":"acme"}]`)) //nolint:errcheck
		case strings.HasPrefix(r.URL.Path, "/api/v1/auth/tokens/") && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

// A sign-in is traded for an API token: that is what lasts, shows up in the
// profile page, and can be revoked. The portal's own token lasts hours.
func TestLoginKeepsARevocableAPIToken(t *testing.T) {
	var calls []string
	stubAPI(t, loginAPI(t, &calls))

	out, err := run(t, "hunter2\n", "login", "--email", "gui@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Logged in as gui@example.com") {
		t.Errorf("output = %q", out)
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Token != "gsp_session" || cfg.TokenID != "tok-1" {
		t.Errorf("stored token=%q id=%q, want the API token and its id", cfg.Token, cfg.TokenID)
	}
	if len(calls) < 2 || calls[1] != "POST /api/v1/auth/tokens Bearer jwt-123" {
		t.Errorf("calls = %v, want the fresh sign-in to mint the token", calls)
	}
}

func TestBrowserLoginEndsInTheSameSession(t *testing.T) {
	var calls []string
	stubAPI(t, loginAPI(t, &calls))
	orig := loginInBrowser
	loginInBrowser = func(*cobra.Command, *App) (string, error) { return "jwt-from-browser", nil }
	t.Cleanup(func() { loginInBrowser = orig })

	if _, err := run(t, "", "login"); err != nil {
		t.Fatal(err)
	}
	cfg, _ := config.Load()
	if cfg.Token != "gsp_session" {
		t.Errorf("token = %q", cfg.Token)
	}
	if calls[0] != "POST /api/v1/auth/tokens Bearer jwt-from-browser" {
		t.Errorf("calls = %v", calls)
	}
}

// An API that cannot mint tokens still leaves the person signed in.
func TestLoginFallsBackToTheShortLivedToken(t *testing.T) {
	stubAPI(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/login":
			w.Write([]byte(`{"token":"jwt-123"}`)) //nolint:errcheck
		case "/api/v1/auth/me":
			w.Write([]byte(`{"email":"gui@example.com"}`)) //nolint:errcheck
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	if _, err := run(t, "hunter2\n", "login", "--email", "gui@example.com"); err != nil {
		t.Fatal(err)
	}
	cfg, _ := config.Load()
	if cfg.Token != "jwt-123" || cfg.TokenID != "" {
		t.Errorf("token=%q id=%q", cfg.Token, cfg.TokenID)
	}
}

// --email takes the password path. The password is read from the same buffered
// reader every prompt uses, so piping it in has to work.
func TestLoginWithEmailReadsThePipedPassword(t *testing.T) {
	var got map[string]string
	stubAPI(t, func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&got) //nolint:errcheck
		w.Write([]byte(`{"token":"t"}`))     //nolint:errcheck
	})

	if _, err := run(t, "hunter2\n", "login", "--email", "gui@example.com"); err != nil {
		t.Fatal(err)
	}
	if got["email"] != "gui@example.com" || got["password"] != "hunter2" {
		t.Errorf("got %v", got)
	}
}

func TestLoginRefusesWhenTheTokenComesFromTheEnvironment(t *testing.T) {
	stubAPI(t, func(http.ResponseWriter, *http.Request) {
		t.Error("should not have called the API")
	})
	t.Setenv("GOSHIP_TOKEN", "from-env")

	_, err := run(t, "", "login", "--email", "a@b.c")
	if err == nil || !strings.Contains(err.Error(), "GOSHIP_TOKEN") {
		t.Fatalf("got %v", err)
	}
}

func TestLogoutRevokesTheTokenAndClearsIt(t *testing.T) {
	var calls []string
	stubAPI(t, loginAPI(t, &calls))
	if err := (&config.Config{Token: "gsp_session", TokenID: "tok-1"}).Save(); err != nil {
		t.Fatal(err)
	}

	if _, err := run(t, "", "logout"); err != nil {
		t.Fatal(err)
	}
	cfg, _ := config.Load()
	if cfg.Token != "" || cfg.TokenID != "" {
		t.Errorf("token=%q id=%q, want both cleared", cfg.Token, cfg.TokenID)
	}
	if len(calls) != 1 || calls[0] != "DELETE /api/v1/auth/tokens/tok-1 Bearer gsp_session" {
		t.Errorf("calls = %v, want the token revoked server-side", calls)
	}
}

// A token the server no longer accepts is as good as revoked: signed out, and
// nothing to report.
func TestLogoutTreatsAnAlreadyRevokedTokenAsRevoked(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusUnauthorized} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			stubAPI(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })
			if err := (&config.Config{Token: "gsp_session", TokenID: "tok-1"}).Save(); err != nil {
				t.Fatal(err)
			}

			out, err := run(t, "", "logout")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out, "Logged out.") {
				t.Errorf("output = %q", out)
			}
			if cfg, _ := config.Load(); cfg.Token != "" || cfg.TokenID != "" {
				t.Errorf("token=%q id=%q, want both cleared", cfg.Token, cfg.TokenID)
			}
		})
	}
}

// When the server could not revoke the token it is still valid there, and the
// person has to hear it: the local copy is gone, so the id in the error is the
// only handle left on it.
func TestLogoutReportsATokenItCouldNotRevoke(t *testing.T) {
	refused := httptest.NewServer(http.NotFoundHandler())
	refused.Close()

	for name, api := range map[string]func(t *testing.T){
		"server error": func(t *testing.T) {
			stubAPI(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
		},
		"rate limited": func(t *testing.T) {
			stubAPI(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) })
		},
		"connection refused": func(t *testing.T) {
			isolateConfig(t)
			t.Setenv("GOSHIP_API", refused.URL)
		},
	} {
		t.Run(name, func(t *testing.T) {
			api(t)
			if err := (&config.Config{Token: "gsp_session", TokenID: "tok-1"}).Save(); err != nil {
				t.Fatal(err)
			}

			out, err := run(t, "", "logout")
			if err == nil {
				t.Fatalf("logout succeeded with output %q, want an error", out)
			}
			for _, want := range []string{"signed out of this machine", "still valid", "goship token rm tok-1"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error = %q, want it to contain %q", err, want)
				}
			}
			if strings.Contains(out, "Logged out.") {
				t.Errorf("output = %q, want no claim of a clean logout", out)
			}
			if cfg, _ := config.Load(); cfg.Token != "" || cfg.TokenID != "" {
				t.Errorf("token=%q id=%q, want both cleared", cfg.Token, cfg.TokenID)
			}
		})
	}
}

// /auth/me's groups are platform team names (acme-atlas), not organizations;
// the CLI shows the organizations from the org list.
func whoamiAPI(t *testing.T) {
	t.Helper()
	stubAPI(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/me":
			w.Write([]byte(`{"id":"u1","email":"gui@example.com","groups":["acme-atlas"]}`)) //nolint:errcheck
		case "/api/v1/orgs":
			w.Write([]byte(`[{"id":"1","slug":"acme"},{"id":"2","slug":"globex"}]`)) //nolint:errcheck
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
}

func TestWhoamiRendersJSONOnDemand(t *testing.T) {
	whoamiAPI(t)

	out, err := run(t, "", "whoami", "--output", "json")
	if err != nil {
		t.Fatal(err)
	}
	var me map[string]any
	if err := json.Unmarshal([]byte(out), &me); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	if me["email"] != "gui@example.com" {
		t.Errorf("got %v", me)
	}
	if orgs, _ := me["orgs"].([]any); len(orgs) != 2 || orgs[0] != "acme" || orgs[1] != "globex" {
		t.Errorf("orgs = %v, want the organizations", me["orgs"])
	}
	if _, ok := me["groups"]; ok {
		t.Errorf("platform groups leaked into the output: %v", me)
	}
}

func TestWhoamiShowsOrganizationsNotTeams(t *testing.T) {
	whoamiAPI(t)
	out, err := run(t, "", "whoami")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "acme") || !strings.Contains(out, "globex") || strings.Contains(out, "acme-atlas") {
		t.Errorf("output:\n%s", out)
	}
}

// A pin on an org the user belongs to survives a login, whatever the
// platform's groups for them look like.
func TestLoginKeepsAValidOrgPin(t *testing.T) {
	var calls []string
	stubAPI(t, loginAPI(t, &calls))
	if err := (&config.Config{Org: "acme", Projects: map[string]string{"acme": "atlas"}}).Save(); err != nil {
		t.Fatal(err)
	}

	out, err := run(t, "hunter2\n", "login", "--email", "gui@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "not a member") {
		t.Errorf("output = %q", out)
	}
	if cfg, _ := config.Load(); cfg.Org != "acme" || cfg.Projects["acme"] != "atlas" {
		t.Errorf("config = %+v, want the pin kept", cfg)
	}
}

func TestLoginDropsAPinOnAnOrgTheUserIsNotIn(t *testing.T) {
	var calls []string
	stubAPI(t, loginAPI(t, &calls))
	if err := (&config.Config{Org: "stranger", Projects: map[string]string{"stranger": "x"}}).Save(); err != nil {
		t.Fatal(err)
	}

	out, err := run(t, "hunter2\n", "login", "--email", "gui@example.com")
	if err != nil || !strings.Contains(out, `not a member of "stranger"`) {
		t.Fatalf("out %q err %v", out, err)
	}
	if cfg, _ := config.Load(); cfg.Org != "" || len(cfg.Projects) != 0 {
		t.Errorf("config = %+v, want the stale pin gone", cfg)
	}
}

func TestOrgUseRejectsAnOrgYouAreNotIn(t *testing.T) {
	stubAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`[{"id":"1","name":"Acme","slug":"acme"}]`)) //nolint:errcheck
	})

	if _, err := run(t, "", "org", "use", "other"); err == nil {
		t.Fatal("expected a membership error")
	}

	if _, err := run(t, "", "org", "use", "acme"); err != nil {
		t.Fatal(err)
	}
	cfg, _ := config.Load()
	if cfg.Org != "acme" {
		t.Errorf("org = %q, want it persisted", cfg.Org)
	}
}

// GOSHIP_TOKEN belongs to the process that has it. A command that saves the
// config must not copy it to disk, where it would outlive the CI job.
func TestSavingTheConfigNeverStoresTheEnvironmentToken(t *testing.T) {
	stubAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`[{"id":"1","name":"Acme","slug":"acme"}]`)) //nolint:errcheck
	})
	t.Setenv("GOSHIP_TOKEN", "gsp_ci_secret")

	if _, err := run(t, "", "org", "use", "acme"); err != nil {
		t.Fatal(err)
	}
	cfg, _ := config.Load()
	if cfg.Org != "acme" || cfg.Token != "" || cfg.API != "" {
		t.Errorf("saved %+v, want only the org", cfg)
	}
}

// An account that belongs to exactly one organization has nothing to choose,
// so requiring `org use` before the first command is pure friction.
func TestSingleOrgAccountsNeedNoSelection(t *testing.T) {
	var gotPath string
	stubAPI(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/orgs":
			w.Write([]byte(`[{"id":"1","slug":"onlyone"}]`)) //nolint:errcheck
			return
		case "/api/v1/orgs/onlyone/projects":
			w.Write([]byte(`[{"slug":"default"}]`)) //nolint:errcheck
			return
		}
		gotPath = r.URL.Path
		w.Write([]byte(`[]`)) //nolint:errcheck
	})
	os.Unsetenv("GOSHIP_ORG")

	if _, err := run(t, "", "apps"); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/api/v1/orgs/onlyone/projects/default/environments/development/apps" {
		t.Errorf("path = %q, want the sole org and project selected automatically", gotPath)
	}
}

// With several orgs and none chosen, a command that ACTS on one org still has
// to ask — guessing would act on the wrong one. (A listing like `apps` instead
// falls back to all; see TestAppsWithNoOrgListsEverything.)
func TestMultipleOrgsStillRequireAChoice(t *testing.T) {
	stubAPI(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"id":"1","slug":"a"},{"id":"2","slug":"b"}]`)) //nolint:errcheck
	})
	os.Unsetenv("GOSHIP_ORG")

	// A mutating command must not guess an org — it still demands a choice.
	_, err := run(t, "", "app", "stop", "some-app")
	if err == nil || !strings.Contains(err.Error(), "goship org use") {
		t.Fatalf("got %v", err)
	}
}

// With no org selected, `app info` (read-only) locates the app across every
// org the user belongs to instead of demanding a choice.
func TestAppInfoFindsAppAcrossOrgs(t *testing.T) {
	stubAPI(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/orgs":
			w.Write([]byte(`[{"id":"1","slug":"a"},{"id":"2","slug":"b"}]`)) //nolint:errcheck
		case "/api/v1/orgs/a/projects", "/api/v1/orgs/b/projects":
			w.Write([]byte(`[{"slug":"default"}]`)) //nolint:errcheck
		case "/api/v1/orgs/a/environments", "/api/v1/orgs/b/environments":
			w.Write([]byte(`[{"slug":"production"}]`)) //nolint:errcheck
		case "/api/v1/orgs/a/projects/default/environments/production/apps/my-game":
			w.WriteHeader(http.StatusNotFound)
		case "/api/v1/orgs/b/projects/default/environments/production/apps/my-game":
			w.Write([]byte(`{"name":"my-game","plan_name":"Small"}`)) //nolint:errcheck
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})
	os.Unsetenv("GOSHIP_ORG")

	out, err := run(t, "", "app", "info", "my-game")
	if err != nil {
		t.Fatalf("app info across orgs: %v", err)
	}
	if !strings.Contains(out, "my-game") {
		t.Errorf("expected the app in output, got %q", out)
	}
}

// A name present in more than one org is ambiguous: info must refuse to guess
// and ask for --org.
func TestAppInfoAmbiguousAcrossOrgs(t *testing.T) {
	stubAPI(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/orgs":
			w.Write([]byte(`[{"id":"1","slug":"a"},{"id":"2","slug":"b"}]`)) //nolint:errcheck
		case "/api/v1/orgs/a/projects", "/api/v1/orgs/b/projects":
			w.Write([]byte(`[{"slug":"default"}]`)) //nolint:errcheck
		case "/api/v1/orgs/a/environments", "/api/v1/orgs/b/environments":
			w.Write([]byte(`[{"slug":"production"}]`)) //nolint:errcheck
		case "/api/v1/orgs/a/projects/default/environments/production/apps/dup", "/api/v1/orgs/b/projects/default/environments/production/apps/dup":
			w.Write([]byte(`{"name":"dup"}`)) //nolint:errcheck
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})
	os.Unsetenv("GOSHIP_ORG")

	_, err := run(t, "", "app", "info", "dup")
	if err == nil || !strings.Contains(err.Error(), "a/default/production") || !strings.Contains(err.Error(), "b/default/production") {
		t.Fatalf("got %v", err)
	}
}
