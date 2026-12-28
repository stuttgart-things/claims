package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/stuttgart-things/claims/internal/orders"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOrdersChange(t *testing.T) {
	f := setupOrderTest(t)
	orderChangeParams, orderChangeReason, orderChangeAutoMerge, orderChangeWait = []string{"size=large"}, "more memory", true, true
	orderChangeReboot = "now"
	var out bytes.Buffer
	if err := runOrdersChange(&out, "ord-ch"); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if len(f.changes) != 1 {
		t.Fatalf("requests %v", f.changes)
	}
	body := f.changes[0]
	if p, _ := body["parameters"].(map[string]any); p["size"] != "large" || len(p) != 1 ||
		body["reason"] != "more memory" || body["autoMerge"] != true || body["resourceVersion"] != "42" || body["reboot"] != "now" || body["rebootAt"] != nil {
		t.Errorf("request %v", body)
	}
	s := out.String()
	// the current value comes from the revision in effect (medium), not the order's parameters
	for _, want := range []string{"Change 2 requested for ord-ch (size: medium -> large)", "rule resize", "ChangePROpen",
		"https://example.com/pr/12 (auto-merge once its checks pass)", "Changing", "changed: NativeVsphereVM web-vm is Ready",
		"Resize run: now, "} {
		if !strings.Contains(s, want) {
			t.Errorf("output misses %q:\n%s", want, s)
		}
	}

	out.Reset()
	if err := runOrdersGet(&out, "ord-ch"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Change:", "2, requested by user:default/persona (size=large), auto-merge rule resize, changed", "Change reason:  more memory", "Change PR:",
		"Resize run:", "evening, ", "(x-xrs/resize-web-vm.yaml)"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("get misses %q:\n%s", want, out.String())
		}
	}
}

func TestOrdersChangeRejected(t *testing.T) {
	setupOrderTest(t)
	orderChangeParams, orderChangeWait = []string{"size=large"}, true
	var out bytes.Buffer
	err := runOrdersChange(&out, "ord-cw")
	if err == nil || !strings.Contains(err.Error(), "change 2 of order ord-cw withdrawn") || !strings.Contains(err.Error(), "too big") {
		t.Fatalf("want withdrawn, got %v\n%s", err, out.String())
	}
}

func TestOrdersChangeRefusedLocally(t *testing.T) {
	f := setupOrderTest(t)
	var out bytes.Buffer
	var ue *usageError
	if err := runOrdersChange(&out, "ord-ch"); !errors.As(err, &ue) || !strings.Contains(err.Error(), "-p name=value") {
		t.Errorf("no -p: %v", err)
	}
	orderChangeParams = []string{"name=other"}
	if err := runOrdersChange(&out, "ord-ch"); err == nil || !strings.Contains(err.Error(), "name cannot be changed (changeable: size)") {
		t.Errorf("unchangeable: %v", err)
	}
	orderChangeParams = []string{"management_cluster=x"}
	if err := runOrdersChange(&out, "ord-ch"); err == nil {
		t.Error("a service parameter was let through")
	}
	orderChangeParams = []string{"size=large"}
	if err := runOrdersChange(&out, "ord-building"); err == nil || !strings.Contains(err.Error(), "only a Ready order") {
		t.Errorf("not Ready: %v", err)
	}
	if len(f.changes) != 0 {
		t.Errorf("sent %v", f.changes)
	}
}

func TestChangeSummaryAndTypes(t *testing.T) {
	if got := changeSummary(map[string]any{"size": "small", "cpu": float64(2)}, map[string]any{"size": "large", "cpu": 4, "disk": "50Gi"}); got != "cpu: 2 -> 4, disk: (default) -> 50Gi, size: small -> large" {
		t.Errorf("summary %q", got)
	}
	if typedValue("integer", "8") != 8 || typedValue("boolean", "true") != true || typedValue("string", "8") != "8" || typedValue("integer", "x") != "x" {
		t.Error("typedValue")
	}
}

func TestRebootRequest(t *testing.T) {
	for _, c := range []struct {
		mode, at, want string
		ok             bool
	}{
		{"", "", "", true}, {"evening", "", "evening", true}, {"NONE", "", "none", true},
		{"", "2026-12-22T07:30:00+01:00", "at", true}, {"at", "2026-12-22T07:30", "at", true},
		{"at", "", "", false}, {"now", "2026-12-22T07:30", "", false}, {"later", "", "", false}, {"at", "tomorrow", "", false},
	} {
		mode, at, err := rebootRequest(c.mode, c.at)
		if (err == nil) != c.ok || mode != c.want || (c.ok && c.at != "" && at == nil) {
			t.Errorf("%q %q: %q %v %v", c.mode, c.at, mode, at, err)
		}
	}
	if got := runWindow(&orders.ChangeRun{Reboot: "none"}); !strings.HasPrefix(got, "none") {
		t.Error(got)
	}
}

func TestRunRowWithdrawn(t *testing.T) {
	var o orders.Order
	o.Spec.Change = &orders.ChangeSpec{Attempt: 3, Run: &orders.ChangeRun{Reboot: "evening"}}
	o.Status.Change = &struct {
		Attempt   int    `json:"attempt"`
		FromPhase string `json:"fromPhase,omitempty"`
		Outcome   string `json:"outcome,omitempty"`
		Delivery  *struct {
			PullRequest *struct {
				Number int    `json:"number"`
				URL    string `json:"url"`
				State  string `json:"state"`
			} `json:"pullRequest,omitempty"`
		} `json:"delivery,omitempty"`
		Run     string `json:"run,omitempty"`
		RunNote string `json:"runNote,omitempty"`
	}{Attempt: 3, Outcome: "Withdrawn", Run: "x/resize-vm.yaml"}
	if got := runRow(&o); got != "none: change withdrawn" {
		t.Errorf("withdrawn: %q", got)
	}
}

// Right after the request the order is still Ready and its status does not
// know the change yet: claims orders watch must not end there.
func TestOrdersWatchPendingChange(t *testing.T) {
	type step struct {
		phase, outcome string
		attempt        int
	}
	for name, c := range map[string]struct {
		steps          []step
		noChange       bool
		timeout        time.Duration
		want, wantErr  string
		wantGets       int
		wantChangeNote bool
	}{
		"changed": {steps: []step{{"Ready", "Changed", 1}, {"ChangePROpen", "", 2}, {"Changing", "", 2}, {"Ready", "Changed", 2}},
			want: "https://example.com/pr/12", wantGets: 4, wantChangeNote: true},
		"first change, no status yet": {steps: []step{{"Ready", "", 0}, {"ChangePROpen", "", 2}, {"Ready", "Changed", 2}},
			want: "ChangePROpen", wantGets: 3, wantChangeNote: true},
		"withdrawn": {steps: []step{{"Ready", "Changed", 1}, {"ChangePROpen", "", 2}, {"Ready", "Withdrawn", 2}},
			wantErr: "change 2 of order ord-x withdrawn: too big", wantGets: 3, wantChangeNote: true},
		"failed": {steps: []step{{"Ready", "Changed", 1}, {"Ready", "Failed", 2}},
			wantErr: "change 2 of order ord-x failed: too big", wantGets: 2, wantChangeNote: true},
		"times out": {steps: []step{{"Ready", "Changed", 1}}, timeout: 20 * time.Millisecond,
			wantErr: "is still Ready after", wantChangeNote: true},
		"an old withdrawn change ends at once": {steps: []step{{"Ready", "Withdrawn", 2}}, wantGets: 1},
		"no change ends at once":               {steps: []step{{"Ready", "", 0}}, noChange: true, wantGets: 1},
	} {
		t.Run(name, func(t *testing.T) {
			gets := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				st := c.steps[min(gets, len(c.steps)-1)]
				gets++
				spec, status := map[string]any{"template": "vm"}, map[string]any{"phase": st.phase}
				if !c.noChange {
					spec["change"] = map[string]any{"attempt": 2}
				}
				if st.attempt > 0 {
					status["change"] = map[string]any{"attempt": st.attempt, "outcome": st.outcome,
						"delivery": map[string]any{"pullRequest": map[string]any{"number": 12, "url": "https://example.com/pr/12"}}}
					status["conditions"] = []any{map[string]any{"type": "Change", "status": "False", "message": "too big"}}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"metadata": map[string]any{"name": "ord-x"}, "spec": spec, "status": status})
			}))
			defer srv.Close()
			setupOrderTest(t)
			t.Setenv(EnvOrdersURL, srv.URL)
			if c.timeout > 0 {
				orderWaitTimeout = c.timeout
			}
			var out bytes.Buffer
			err := runOrdersWatch(&out, "ord-x")
			if c.wantErr == "" && err != nil || c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)) {
				t.Fatalf("error %v, want %q\n%s", err, c.wantErr, out.String())
			}
			if c.wantGets > 0 && gets != c.wantGets {
				t.Errorf("%d polls, want %d\n%s", gets, c.wantGets, out.String())
			}
			if !strings.Contains(out.String(), c.want) || strings.Contains(out.String(), "(change 2 requested, its pull request follows)") != c.wantChangeNote {
				t.Errorf("output:\n%s", out.String())
			}
		})
	}
}
