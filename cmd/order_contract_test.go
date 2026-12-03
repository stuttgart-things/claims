package cmd

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stuttgart-things/claims/internal/orders"
	"github.com/stuttgart-things/claims/internal/templates"
)

// TestOrderContract pins what scripts rely on from
//
//	claims order <template> --cluster <c> -p ... --wait --timeout <t> --non-interactive -o json
//
// (a release gate, for one, judges a release by this exit code): 0 only for
// Ready, 3 only for 401/403, every other end non-zero, and stdout is the
// order as JSON on success and empty otherwise. The catalog read before the
// POST must never change that: whatever it answers, claims orders anyway.
func TestOrderContract(t *testing.T) {
	type tc struct {
		postID     string // the order the POST creates (its reads: contractOrder)
		postStatus int
		postBody   map[string]any
		wait       bool
		exit       int
		stdout     bool // the order as JSON on stdout
	}
	rows := map[string]tc{
		"Ready":                     {postID: "c-ready", wait: true, exit: 0, stdout: true},
		"no --wait: accepted":       {postID: "c-stuck", exit: 0, stdout: true},
		"Failed":                    {postID: "c-failed", wait: true, exit: exitCodeError},
		"Cancelled":                 {postID: "c-cancelled", wait: true, exit: exitCodeError},
		"Dismissed":                 {postID: "c-dismissed", wait: true, exit: exitCodeError},
		"timeout":                   {postID: "c-stuck", wait: true, exit: exitCodeError},
		"connection drop":           {postID: "c-drop", wait: true, exit: exitCodeError},
		"5xx while waiting":         {postID: "c-503", wait: true, exit: exitCodeError},
		"403 while waiting":         {postID: "c-403", wait: true, exit: exitCodeDenied},
		"404 while waiting":         {postID: "c-404", wait: true, exit: exitCodeNotFound},
		"POST 400 field errors":     {postStatus: 400, postBody: map[string]any{"error": "invalid parameters", "fields": map[string]string{"name": "does not match ^dev-"}}, wait: true, exit: exitCodeError},
		"POST 401":                  {postStatus: 401, postBody: map[string]any{"error": "unauthorized"}, wait: true, exit: exitCodeDenied},
		"POST 403 role":             {postStatus: 403, postBody: map[string]any{"error": "forbidden: missing role for this template"}, wait: true, exit: exitCodeDenied},
		"POST 403 auto-merge rule":  {postStatus: 403, postBody: map[string]any{"error": "auto-merge not allowed on mc-a"}, wait: true, exit: exitCodeDenied},
		"POST 409 cordoned":         {postStatus: 409, postBody: map[string]any{"error": "management cluster mc-a is cordoned"}, wait: true, exit: exitCodeError},
		"POST 503":                  {postStatus: 503, postBody: map[string]any{"error": "unavailable"}, wait: true, exit: exitCodeError},
		"POST 404 unknown template": {postStatus: 404, postBody: map[string]any{"error": "template not found"}, wait: true, exit: exitCodeNotFound},
	}
	// How the catalog read before the POST goes; none of these may change
	// a row's outcome.
	catalogs := map[string]struct {
		status int
		delay  time.Duration
	}{
		"catalog ok":      {},
		"catalog 401":     {status: 401},
		"catalog 403":     {status: 403},
		"catalog 404":     {status: 404},
		"catalog 500":     {status: 500},
		"catalog 503":     {status: 503},
		"catalog timeout": {delay: 200 * time.Millisecond},
		"catalog garbage": {status: -1},
	}
	for rowName, row := range rows {
		for catName, cat := range catalogs {
			t.Run(rowName+"/"+catName, func(t *testing.T) {
				f := setupOrderTest(t)
				f.catalogStatus, f.catalogDelay = cat.status, cat.delay
				f.postID, f.postStatus, f.postBody = row.postID, row.postStatus, row.postBody
				catalogTimeout = 50 * time.Millisecond
				orderWaitTimeout = 50 * time.Millisecond
				orderCluster, orderParams, orderWait, outputFlag = "mc-a", []string{"name=demo"}, row.wait, "json"

				var out bytes.Buffer
				err := runOrder(&out, []string{"vm"})
				if got := exitOf(err); got != row.exit {
					t.Fatalf("exit %d, want %d (err %v)", got, row.exit, err)
				}
				if len(f.created) != 1 {
					t.Fatalf("%d POSTs, want 1: the catalog read must not stop the order", len(f.created))
				}
				if f.catalogReads == 0 {
					t.Error("the catalog was not read")
				}
				if !row.stdout {
					if out.Len() != 0 {
						t.Errorf("stdout on failure: %q", out.String())
					}
					return
				}
				var o map[string]any
				if err := json.Unmarshal(out.Bytes(), &o); err != nil {
					t.Fatalf("stdout is not the order as JSON: %v\n%s", err, out.String())
				}
				if id := o["metadata"].(map[string]any)["name"]; id != row.postID {
					t.Errorf("stdout order %v, want %s", id, row.postID)
				}
			})
		}
	}
}

func exitOf(err error) int {
	if err == nil {
		return 0
	}
	return exitCode(err)
}

// A value for a field the role profile fixes is sent as given (the server
// replaces it), with a warning on stderr; exit code and stdout unchanged.
func TestOrderFixedFieldWarning(t *testing.T) {
	for name, tc := range map[string]struct {
		lab  string
		warn bool
	}{
		"other value": {"lab-b", true},
		"same value":  {"lab-a", false},
		"not given":   {"", false},
	} {
		t.Run(name, func(t *testing.T) {
			f := setupOrderTest(t)
			var warn bytes.Buffer
			warnOut = &warn
			orderCluster, outputFlag = "mc-a", "json"
			orderParams = []string{"name=demo"}
			if tc.lab != "" {
				orderParams = append(orderParams, "lab="+tc.lab)
			}
			var out bytes.Buffer
			if err := runOrder(&out, []string{"vm"}); err != nil {
				t.Fatal(err)
			}
			want := "lab is fixed by your profile to lab-a, your value is ignored"
			if got := strings.Contains(warn.String(), want); got != tc.warn {
				t.Errorf("warning %v, want %v: %q", got, tc.warn, warn.String())
			}
			if strings.Contains(out.String(), "warning") || json.Unmarshal(out.Bytes(), &map[string]any{}) != nil {
				t.Errorf("stdout is not just the order: %q", out.String())
			}
			sent, ok := f.created[0]["parameters"].(map[string]any)["lab"]
			if tc.lab == "" && ok || tc.lab != "" && sent != tc.lab {
				t.Errorf("lab sent %v (%v), want it as given", sent, ok)
			}
		})
	}
}

func TestCatalogTemplates(t *testing.T) {
	setupOrderTest(t)
	var out bytes.Buffer
	if err := runTemplates(&out, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "CLUSTERS") || !strings.Contains(out.String(), "mc-a") {
		t.Errorf("list:\n%s", out.String())
	}
	out.Reset()
	if err := runTemplates(&out, []string{"vm"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Management clusters: mc-a", "fixed: lab-a"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("detail lacks %q:\n%s", want, out.String())
		}
	}
	// -o json: the service's objects as sent, managementClusters included.
	outputFlag = "json"
	out.Reset()
	if err := runTemplates(&out, nil); err != nil {
		t.Fatal(err)
	}
	var items []map[string]any
	if err := json.Unmarshal(out.Bytes(), &items); err != nil || len(items) != 1 || items[0][orders.CatalogField] == nil {
		t.Errorf("json %v: %s", err, out.String())
	}
}

func TestTemplatesWithoutOrderService(t *testing.T) {
	setupOrderTest(t)
	t.Setenv(EnvOrdersURL, "")
	var warn, out bytes.Buffer
	warnOut = &warn
	if err := runTemplates(&out, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(warn.String(), "not filtered by management cluster") || strings.Contains(out.String(), "CLUSTERS") {
		t.Errorf("fallback: warn %q, out:\n%s", warn.String(), out.String())
	}
}

func TestPickClusterSingle(t *testing.T) {
	name, err := pickCluster([]orders.CatalogCluster{{Name: "mc-a"}})
	if err != nil || name != "mc-a" {
		t.Errorf("%q %v", name, err)
	}
	if _, err := pickCluster(nil); err == nil {
		t.Error("no cluster: no error")
	}
}

// Which fields apply and which are required follows the fixed values, as
// on the server, not a value given for a fixed field; values kept are sent
// as given.
func TestFixedControlsShowWhen(t *testing.T) {
	tmpl := &templates.ClaimTemplate{Spec: templates.ClaimTemplateSpec{Parameters: []templates.Parameter{
		{Name: "use_case", Hidden: true, Fixed: true, Default: "dev", Enum: []string{"dev"}},
		{Name: "dev_size", Required: true, ShowWhen: map[string][]string{"use_case": {"dev"}}},
		{Name: "prod_tier", ShowWhen: map[string][]string{"use_case": {"prod"}}},
	}}}
	p := map[string]any{"use_case": "prod", "prod_tier": "gold"}
	if got := missingRequired(tmpl, withFixed(tmpl, p)); len(got) != 1 || got[0] != "dev_size" {
		t.Errorf("missing %v, want [dev_size] (use_case is fixed to dev)", got)
	}
	p["dev_size"] = "s"
	sent := dropInactiveAsServer(tmpl, p)
	if _, ok := sent["prod_tier"]; ok {
		t.Errorf("prod_tier sent though use_case is fixed to dev: %v", sent)
	}
	if sent["dev_size"] != "s" || sent["use_case"] != "prod" {
		t.Errorf("sent %v, want dev_size and use_case as given", sent)
	}
}

// Against an order service without a catalog (501, or an older one without
// the route: 404 on the list) claims templates falls back to
// claim-machinery-api.
func TestTemplatesOlderOrderService(t *testing.T) {
	for _, status := range []int{501, 404} {
		f := setupOrderTest(t)
		f.catalogStatus = status
		var warn, out bytes.Buffer
		warnOut = &warn
		if err := runTemplates(&out, nil); err != nil {
			t.Fatalf("%d: %v", status, err)
		}
		if !strings.Contains(warn.String(), "no template catalog") || !strings.Contains(out.String(), "vm") {
			t.Errorf("%d: warn %q out %q", status, warn.String(), out.String())
		}
	}
}
