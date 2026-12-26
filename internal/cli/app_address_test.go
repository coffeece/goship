package cli

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// A new app's address is known before its first deploy; `app create` says
// where it will answer, above the billing line.
func TestAppCreateSaysWhereTheAppWillAnswer(t *testing.T) {
	const line = "It will answer at https://api-x7k2p9.apps.goship.sh after the first deploy."
	for _, tc := range []struct {
		name, reply string
		want        bool
	}{
		{"address", `{"name":"api","addresses":["api-x7k2p9.apps.goship.sh"]}`, true},
		{"address and held billing", `{"name":"api","addresses":["api-x7k2p9.apps.goship.sh"],"billing_starts_at":"` + billingLater + `"}`, true},
		{"no address", `{"name":"api"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			billingAPI(t, http.MethodPost, appsPath, tc.reply)
			out, err := run(t, "", "app", "create", "api", "--platform", "go")
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(out, line+"\n"); got != tc.want {
				t.Errorf("address line present = %v, want %v:\n%s", got, tc.want, out)
			}
			if !tc.want && strings.Contains(out, "first deploy") {
				t.Errorf("output promises an address it does not have:\n%s", out)
			}
			if strings.Contains(tc.reply, "billing_starts_at") && !strings.HasSuffix(out, laterLine+"\n") {
				t.Errorf("the billing line should stay last:\n%s", out)
			}
		})
	}
}

// -o json is one document: the address is in the app, with no line added.
func TestAppCreateJSONCarriesTheAddress(t *testing.T) {
	billingAPI(t, http.MethodPost, appsPath, `{"name":"api","addresses":["api-x7k2p9.apps.goship.sh"]}`)
	out, err := run(t, "", "app", "create", "api", "--platform", "go", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Addresses []string `json:"addresses"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || len(got.Addresses) != 1 || got.Addresses[0] != "api-x7k2p9.apps.goship.sh" {
		t.Errorf("stdout is not the app with its address: %v\n%s", err, out)
	}
}
