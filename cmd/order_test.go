package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stuttgart-things/claims/internal/orders"
	"github.com/stuttgart-things/claims/internal/templates"
)

// fakeOrderService is machinery-order-service and claim-machinery-api in one.
type fakeOrderService struct {
	mu        sync.Mutex
	created   []map[string]any
	auth      []string
	gets      int
	amGets    int
	tdGets    int
	teardowns []map[string]any
	extends   []map[string]any
	changes   []map[string]any
	chGets    int

	// contract knobs (TestOrderContract)
	catalogStatus int           // non-zero: the catalog answers this status (-1: 200, not JSON)
	catalogDelay  time.Duration // the catalog answers this late
	catalogReads  int
	postID        string // the ID a created order gets (default ord-1)
	postStatus    int    // non-zero: POST /orders answers this status
	postBody      map[string]any

	// claims status (status_test.go): GET /orders answers listItems and
	// records its queries; GET /orders/{id} answers a listItem by its ID.
	listItems   []map[string]any
	listQueries []string
	listStatus  int // non-zero: GET /orders answers this status

	msgQueries []string         // GET /messages (mcp_test.go)
	actions    []map[string]any // POST cancel/dismiss: action, id, body
}

// vmCatalog is the vm template as the order service's catalog serves it:
// the effective schema (lab fixed by the role profile) and its clusters.
func vmCatalog() map[string]any {
	return map[string]any{
		"metadata": map[string]any{"name": "vm", "title": "A VM"},
		"spec": map[string]any{"type": "vm", "parameters": []any{
			map[string]any{"name": "name", "type": "string", "required": true},
			map[string]any{"name": "size", "type": "string", "required": true, "default": "small", "enum": []string{"small", "large"}, "changeable": true},
			map[string]any{"name": "disk", "type": "string", "showWhen": map[string]any{"size": []string{"large"}}},
			map[string]any{"name": "lab", "type": "string", "hidden": true, "fixed": true, "default": "lab-a", "enum": []string{"lab-a"}},
			map[string]any{"name": "owner", "type": "string", "identity": "owner",
				"allowedOwners": []string{"user:default/jane", "group:default/ai-personas"}},
		}},
		"managementClusters": []any{map[string]any{"name": "mc-a", "lab": "lab-a", "ready": true}},
	}
}

// catalogRead answers false after writing the knob's failure, if any.
func (f *fakeOrderService) catalogRead(w http.ResponseWriter) bool {
	f.mu.Lock()
	f.catalogReads++
	status, delay := f.catalogStatus, f.catalogDelay
	f.mu.Unlock()
	if delay > 0 {
		time.Sleep(delay)
	}
	if status == -1 { // 200 with a body that does not decode
		_, _ = w.Write([]byte("<html>not json</html>"))
		return false
	}
	if status != 0 {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "catalog says " + http.StatusText(status)})
		return false
	}
	return true
}

func (f *fakeOrderService) handler(t *testing.T) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/claim-templates", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{map[string]any{
			"metadata": map[string]any{"name": "vm", "title": "A VM"},
			"spec": map[string]any{"type": "vm", "parameters": []any{
				map[string]any{"name": "name", "type": "string", "required": true},
				map[string]any{"name": "size", "type": "string", "required": true, "default": "small", "enum": []string{"small", "large"}},
				map[string]any{"name": "disk", "type": "string", "showWhen": map[string]any{"size": []string{"large"}}},
			}},
		}}})
	})
	mux.HandleFunc("GET /api/v1/claim-templates/{name}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("name") != "vm" {
			w.WriteHeader(404)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "template not found"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"metadata": map[string]any{"name": "vm", "title": "A VM"},
			"spec": map[string]any{"type": "vm", "parameters": []any{
				map[string]any{"name": "name", "type": "string", "required": true},
				map[string]any{"name": "size", "type": "string", "required": true, "default": "small", "enum": []string{"small", "large"}},
				map[string]any{"name": "disk", "type": "string", "showWhen": map[string]any{"size": []string{"large"}}},
				map[string]any{"name": "owner", "type": "string", "identity": "owner",
					"allowedOwners": []string{"user:default/jane", "group:default/ai-personas"}},
			}},
		})
	})
	mux.HandleFunc("GET /api/v1/templates", func(w http.ResponseWriter, r *http.Request) {
		if !f.catalogRead(w) {
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"kind": "TemplateList", "items": []any{vmCatalog()}})
	})
	mux.HandleFunc("GET /api/v1/templates/{name}", func(w http.ResponseWriter, r *http.Request) {
		if !f.catalogRead(w) {
			return
		}
		if r.PathValue("name") != "vm" {
			w.WriteHeader(404)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": fmt.Sprintf("template %q: you may not order it", r.PathValue("name"))})
			return
		}
		_ = json.NewEncoder(w).Encode(vmCatalog())
	})
	mux.HandleFunc("GET /api/v1/management-clusters", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{map[string]any{"name": "mc-a", "lab": "lab-a", "cordoned": false,
			"autoMerge": map[string]any{"rules": []any{map[string]any{"name": "personas", "groups": []string{"group:default/ai-personas"},
				"templates": []string{"vm"}, "parameters": map[string]any{"size": []string{"small"}}}}}},
			map[string]any{"name": "mc-b", "lab": "lab-b", "allowedKinds": []string{"MinioBucket"}, "futureField": "kept",
				"lifetime": map[string]any{"default": "168h0m0s", "max": "720h0m0s"},
				"targetClusters": map[string]any{"rules": []any{map[string]any{"name": "abnahme-106", "users": []string{"user:default/mcfly"},
					"clusters": []string{"apps-dev"}, "templates": []string{"minio-bucket"}}}}},
		}})
	})
	mux.HandleFunc("POST /api/v1/orders", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.created = append(f.created, body)
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		postID, postStatus, postBody := f.postID, f.postStatus, f.postBody
		f.mu.Unlock()
		if postStatus != 0 {
			w.WriteHeader(postStatus)
			_ = json.NewEncoder(w).Encode(postBody)
			return
		}
		if postID == "" {
			postID = "ord-1"
		}
		if body["autoMerge"] == true && body["parameters"].(map[string]any)["size"] != "small" {
			w.WriteHeader(403)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "auto-merge not allowed on mc-a: personas: size=large not in [small]"})
			return
		}
		if body["managementCluster"] == "denied" {
			w.WriteHeader(403)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "forbidden: template orderRoles"})
			return
		}
		spec := map[string]any{"template": body["template"], "placement": map[string]any{"managementCluster": body["managementCluster"]}}
		status := map[string]any{"phase": "Ordered", "message": "accepted"}
		if body["lifetime"] != nil {
			exp := time.Now().Add(49 * time.Hour).UTC().Format(time.RFC3339)
			spec["lifetime"] = map[string]any{"requested": "48h0m0s", "source": "orderer", "expiresAt": exp}
			status["expiresAt"] = exp
		}
		if body["autoMerge"] == true {
			spec["autoMerge"] = map[string]any{"rule": "personas"}
		}
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"metadata": map[string]any{"name": postID},
			"spec":     spec,
			"status":   status,
		})
	})
	// ord-lt: an order with a lifetime (machinery-order-service#30).
	mux.HandleFunc("POST /api/v1/orders/{id}/extend", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.extends = append(f.extends, body)
		f.mu.Unlock()
		if body["lifetime"] == "40d" {
			w.WriteHeader(400)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "lifetime: the order may live until 2027-01-18T10:00:00Z at the latest",
				"fields": map[string]any{"lifetime": "past the limit"}})
			return
		}
		exp := time.Now().Add(7 * 24 * time.Hour).UTC().Format(time.RFC3339)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"metadata": map[string]any{"name": r.PathValue("id")},
			"spec": map[string]any{"lifetime": map[string]any{"requested": "168h0m0s", "source": "default", "expiresAt": exp,
				"limit": "2027-01-18T10:00:00Z", "extensions": []any{map[string]any{"by": "user:default/pat", "at": exp, "to": exp}}}},
			// status.expiresAt is still the old expiry: the controller has
			// not run since the extension (#117).
			"status": map[string]any{"phase": "TeardownPROpen", "expiresAt": time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)},
		})
	})
	mux.HandleFunc("GET /api/v1/orders/ord-am", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.amGets++
		n := f.amGets
		f.mu.Unlock()
		steps := []struct{ phase, msg string }{
			{"PROpen", "pull request https://example.com/pr/8"},
			{"PROpen", "pull request https://example.com/pr/8; auto-merge: waiting for checks: validate"},
			{"PROpen", "pull request https://example.com/pr/8; auto-merge: waiting for checks: validate"},
			{"PROpen", "pull request https://example.com/pr/8; auto-merge: cannot read checks: 403"},
			{"Ready", "ready"},
		}
		st := steps[min(n-1, len(steps)-1)]
		_ = json.NewEncoder(w).Encode(map[string]any{
			"metadata": map[string]any{"name": "ord-am"},
			"spec":     map[string]any{"autoMerge": map[string]any{"rule": "personas"}},
			"status": map[string]any{"phase": st.phase, "message": st.msg,
				"delivery":   map[string]any{"pullRequest": map[string]any{"number": 8, "url": "https://example.com/pr/8"}},
				"conditions": []any{map[string]any{"type": "AutoMerge", "status": "Unknown", "reason": "Waiting", "message": "403 Resource not accessible by integration"}}},
		})
	})
	// ord-ch: a change that goes through; ord-cw: one that is rejected.
	mux.HandleFunc("POST /api/v1/orders/{id}/change", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.changes = append(f.changes, body)
		f.mu.Unlock()
		ch := map[string]any{"attempt": 2, "requestedBy": "user:default/persona", "reason": body["reason"], "parameters": body["parameters"]}
		if body["autoMerge"] == true {
			ch["autoMerge"] = map[string]any{"rule": "resize"}
		}
		if rb, _ := body["reboot"].(string); rb != "" {
			ch["run"] = map[string]any{"reboot": rb, "notBefore": "2026-12-21T18:00:00Z", "expires": "2026-12-22T18:00:00Z"}
		}
		w.WriteHeader(202)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"metadata": map[string]any{"name": r.PathValue("id")},
			"spec":     map[string]any{"template": "vm", "change": ch},
			"status":   map[string]any{"phase": "Ready"},
		})
	})
	for _, id := range []string{"ord-ch", "ord-cw"} {
		mux.HandleFunc("GET /api/v1/orders/"+id, func(w http.ResponseWriter, r *http.Request) {
			f.mu.Lock()
			n := 0
			if len(f.changes) > 0 {
				f.chGets++
				n = f.chGets
			}
			f.mu.Unlock()
			type step struct{ phase, outcome, msg string }
			steps := []step{{"ChangePROpen", "", "change pull request https://example.com/pr/12"},
				{"Changing", "", "change merged"}, {"Ready", "Changed", "changed: NativeVsphereVM web-vm is Ready"}}
			if id == "ord-cw" {
				steps = []step{{"ChangePROpen", "", "change pull request https://example.com/pr/12"},
					{"Ready", "Withdrawn", "change rejected by user:default/pe: too big; change pull request closed"}}
			}
			spec := map[string]any{"template": "vm", "parameters": map[string]any{"name": "web", "size": "small"},
				"rendered":  map[string]any{"parameters": map[string]any{"name": "web", "size": "small", "owner": "group:default/ai-personas"}},
				"revisions": []any{map[string]any{"attempt": 1, "rendered": map[string]any{"parameters": map[string]any{"name": "web", "size": "medium"}}}}}
			xr := map[string]any{"kind": "NativeVsphereVM", "name": "web-vm", "namespace": "default"}
			status := map[string]any{"phase": "Ready", "revision": 1, "xrRef": xr}
			if n > 0 {
				st := steps[min(n-1, len(steps)-1)]
				ch := map[string]any{"attempt": 2, "requestedBy": "user:default/persona", "reason": "more memory",
					"parameters": map[string]any{"size": "large"}}
				if id == "ord-ch" {
					ch["autoMerge"] = map[string]any{"rule": "resize"}
				}
				ch["run"] = map[string]any{"reboot": "evening", "notBefore": "2026-12-21T18:00:00Z", "expires": "2026-12-21T21:00:00Z"}
				spec["change"] = ch
				status = map[string]any{"phase": st.phase, "message": st.msg, "revision": 1, "xrRef": xr,
					"change": map[string]any{"attempt": 2, "outcome": st.outcome, "run": "x-xrs/resize-web-vm.yaml",
						"delivery": map[string]any{"pullRequest": map[string]any{"number": 12, "url": "https://example.com/pr/12"}}}}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"metadata": map[string]any{"name": id, "resourceVersion": "42"}, "spec": spec, "status": status})
		})
	}
	// ord-td: a teardown that goes through; ord-wd: one that is withdrawn.
	// cancel and dismiss record their bodies (mcp_test.go) and answer the
	// order in the phase they lead to.
	for action, phase := range map[string]string{"cancel": "PROpen", "dismiss": "Dismissed"} {
		mux.HandleFunc("POST /api/v1/orders/{id}/"+action, func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.mu.Lock()
			f.actions = append(f.actions, map[string]any{"action": action, "id": r.PathValue("id"), "body": body})
			f.mu.Unlock()
			status := map[string]int{"cancel": 202, "dismiss": 200}[action]
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"metadata": map[string]any{"name": r.PathValue("id")},
				"status":   map[string]any{"phase": phase},
			})
		})
	}
	mux.HandleFunc("POST /api/v1/orders/{id}/teardown", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.teardowns = append(f.teardowns, body)
		f.mu.Unlock()
		td := map[string]any{"attempt": 1, "requestedBy": "user:default/persona", "reason": body["reason"]}
		if body["autoMerge"] == true {
			td["autoMerge"] = map[string]any{"rule": "personas"}
		}
		w.WriteHeader(202)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"metadata": map[string]any{"name": r.PathValue("id")},
			"spec":     map[string]any{"teardown": td},
			"status":   map[string]any{"phase": "Ready"},
		})
	})
	for _, id := range []string{"ord-td", "ord-wd"} {
		mux.HandleFunc("GET /api/v1/orders/"+id, func(w http.ResponseWriter, r *http.Request) {
			f.mu.Lock()
			f.tdGets++
			n := f.tdGets
			f.mu.Unlock()
			type step struct{ phase, outcome, msg string }
			steps := []step{{"Ready", "", "ready"}, {"TeardownPROpen", "", "teardown pull request https://example.com/pr/9"},
				{"TearingDown", "", "teardown merged"}, {"Deleted", "Deleted", "torn down"}}
			if id == "ord-wd" {
				steps = []step{{"Ready", "", "ready"}, {"TeardownPROpen", "", "teardown pull request https://example.com/pr/9"},
					{"Ready", "Withdrawn", "teardown withdrawn: pull request closed without a merge"}}
			}
			st := steps[min(n-1, len(steps)-1)]
			status := map[string]any{"phase": st.phase, "message": st.msg, "live": map[string]any{"address": "192.0.2.11"}}
			if st.phase != "Ready" || st.outcome != "" {
				status["teardown"] = map[string]any{"attempt": 1, "outcome": st.outcome,
					"delivery": map[string]any{"pullRequest": map[string]any{"number": 9, "url": "https://example.com/pr/9"}}}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"metadata": map[string]any{"name": id},
				"spec":     map[string]any{"teardown": map[string]any{"attempt": 1, "requestedBy": "user:default/persona", "autoMerge": map[string]any{"rule": "personas"}}},
				"status":   status,
			})
		})
	}
	mux.HandleFunc("GET /api/v1/orders/ord-building", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"metadata": map[string]any{"name": "ord-building"},
			"status":   map[string]any{"phase": "Building", "live": map[string]any{"found": true, "address": "192.0.2.12"}},
		})
	})
	mux.HandleFunc("GET /api/v1/orders", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.listQueries = append(f.listQueries, r.URL.RawQuery)
		items, status := f.listItems, f.listStatus
		f.mu.Unlock()
		if status != 0 {
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "list says " + http.StatusText(status)})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"kind": "OrderList", "items": items})
	})
	mux.HandleFunc("GET /api/v1/messages", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.msgQueries = append(f.msgQueries, r.URL.RawQuery)
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{map[string]any{
			"id": "ord-7-2", "orderId": "ord-7", "recipient": "user:default/jane", "phase": "Ready",
			"title": "vm web is ready", "text": "ssh web", "time": "2026-12-19T10:05:00Z"}}})
	})
	mux.HandleFunc("POST /api/v1/messages/{id}/read", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != "ord-7-2" {
			w.WriteHeader(404)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "message not found"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "ord-7-2", "orderId": "ord-7", "phase": "Ready", "title": "vm web is ready", "read": true})
	})
	mux.HandleFunc("GET /api/v1/orders/{id}", func(w http.ResponseWriter, r *http.Request) {
		if id := r.PathValue("id"); strings.HasPrefix(id, "c-") {
			contractOrder(w, id)
			return
		}
		f.mu.Lock()
		items := f.listItems
		f.mu.Unlock()
		for _, it := range items {
			if it["metadata"].(map[string]any)["name"] == r.PathValue("id") {
				_ = json.NewEncoder(w).Encode(it)
				return
			}
		}
		if r.PathValue("id") != "ord-1" {
			w.WriteHeader(404)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "order not found"})
			return
		}
		f.mu.Lock()
		f.gets++
		phase := []string{"Ordered", "PROpen", "Ready"}[min(f.gets-1, 2)]
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"metadata": map[string]any{"name": "ord-1"},
			"status": map[string]any{"phase": phase, "live": map[string]any{"address": "192.0.2.10"},
				"delivery": map[string]any{"pullRequest": map[string]any{"number": 7, "url": "https://example.com/pr/7"}}},
		})
	})
	return mux
}

// contractOrder answers a read of a contract order c-<case>.
func contractOrder(w http.ResponseWriter, id string) {
	phase := map[string]string{"c-ready": "Ready", "c-failed": "Failed", "c-cancelled": "Cancelled", "c-dismissed": "Dismissed", "c-stuck": "PROpen"}[id]
	switch id {
	case "c-drop": // the connection breaks off
		if hj, ok := w.(http.Hijacker); ok {
			if conn, _, err := hj.Hijack(); err == nil {
				_ = conn.Close()
				return
			}
		}
		panic(http.ErrAbortHandler)
	case "c-503":
		w.WriteHeader(503)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "unavailable"})
		return
	case "c-403":
		w.WriteHeader(403)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "forbidden"})
		return
	case "c-404":
		w.WriteHeader(404)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "order not found"})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"metadata": map[string]any{"name": id},
		"status":   map[string]any{"phase": phase, "message": "contract " + phase},
	})
}

func setupOrderTest(t *testing.T) *fakeOrderService {
	t.Helper()
	f := &fakeOrderService{}
	srv := httptest.NewServer(f.handler(t))
	t.Cleanup(srv.Close)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAIMS_CONFIG_FILE", filepath.Join(t.TempDir(), "config.yaml"))
	t.Setenv("CLAIM_API_URL", srv.URL)
	t.Setenv(EnvOrdersURL, srv.URL)
	t.Setenv("CLAIM_API_TOKEN", "test-token")
	reset := func() {
		orderCluster, orderReason, orderParams, orderParamsFile = "", "", nil, ""
		orderAutoMerge, orderLifetime, extendLifetime, extendUntil = false, "", "", ""
		orderWait, orderNonInter, outputFlag = false, true, "table"
		orderWaitTimeout, watchInterval, watchUntil = time.Minute, time.Millisecond, ""
		timeoutSet = false
		teardownReason, teardownAutoMerge, teardownWait, teardownTimeout = "", false, false, time.Minute
		orderChangeParams, orderChangeReason, orderChangeAutoMerge, orderChangeWait, orderChangeTimeout = nil, "", false, false, time.Minute
		orderChangeReboot, orderChangeRebootAt = "", ""
		mcpChangeWait, mcpChangePoll = 2*time.Second, 5*time.Millisecond
		statusAll, statusWatch = false, false
		ordersURLFlag, orderAPIURLFlag = "", ""
		catalogTimeout = 15 * time.Second
		warnOut = io.Discard
	}
	reset()
	t.Cleanup(reset)
	return f
}

func TestOrderProgrammatic(t *testing.T) {
	f := setupOrderTest(t)

	// Missing pieces are usage errors that name the flag (exit 2).
	for name, tc := range map[string]struct {
		args    []string
		cluster string
		params  []string
		want    string
	}{
		"no template": {nil, "mc-a", nil, "claims templates"},
		"no cluster":  {[]string{"vm"}, "", []string{"name=x"}, "--cluster is required"},
		"no name":     {[]string{"vm"}, "mc-a", nil, "missing required parameters: name"},
	} {
		t.Run(name, func(t *testing.T) {
			orderCluster, orderParams = tc.cluster, tc.params
			err := runOrder(&bytes.Buffer{}, tc.args)
			if err == nil || !strings.Contains(err.Error(), tc.want) || exitCode(err) != exitCodeUsage {
				t.Errorf("err %v (exit %d)", err, exitCode(err))
			}
		})
	}
	if len(f.created) != 0 {
		t.Fatalf("ordered despite errors: %v", f.created)
	}

	// A good order: inactive parameters dropped, token sent, JSON out.
	orderCluster, orderReason, outputFlag = "mc-a", "test", "json"
	orderParams = []string{"name=demo", "disk=100"}
	var out bytes.Buffer
	if err := runOrder(&out, []string{"vm"}); err != nil {
		t.Fatal(err)
	}
	got := f.created[0]
	p := got["parameters"].(map[string]any)
	if got["template"] != "vm" || got["managementCluster"] != "mc-a" || got["reason"] != "test" || p["name"] != "demo" {
		t.Errorf("request %v", got)
	}
	if _, ok := p["disk"]; ok {
		t.Error("disk (showWhen size=large) was sent for size small")
	}
	if f.auth[0] != "Bearer test-token" {
		t.Errorf("auth %q", f.auth[0])
	}
	var o map[string]any
	if err := json.Unmarshal(out.Bytes(), &o); err != nil || o["status"].(map[string]any)["phase"] != "Ordered" {
		t.Errorf("json out %q: %v", out.String(), err)
	}

	// The server's 403 reason passes through, exit 3.
	orderCluster, outputFlag = "denied", "table"
	err := runOrder(&bytes.Buffer{}, []string{"vm"})
	if err == nil || !strings.Contains(err.Error(), "orderRoles") || exitCode(err) != exitCodeDenied {
		t.Errorf("denied: %v (exit %d)", err, exitCode(err))
	}
	if !strings.Contains(err.Error(), "order of template vm on denied refused") {
		t.Errorf("denied does not name the template: %v", err)
	}
}

func TestOrderWaitAndOrders(t *testing.T) {
	setupOrderTest(t)
	orderCluster, orderParams, orderWait = "mc-a", []string{"name=demo"}, true
	var out bytes.Buffer
	if err := runOrder(&out, []string{"vm"}); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	if !strings.Contains(s, "PROpen") || !strings.Contains(s, "https://example.com/pr/7 (waits for an approval or a merge: claims orders approve|reject ") || !strings.Contains(s, "address 192.0.2.10") {
		t.Errorf("wait output:\n%s", s)
	}

	out.Reset()
	if err := runOrdersGet(&out, "ord-1"); err != nil || !strings.Contains(out.String(), "Pull request:") {
		t.Errorf("get: %v\n%s", err, out.String())
	}
	err := runOrdersGet(&bytes.Buffer{}, "ord-nope")
	if exitCode(err) != exitCodeNotFound {
		t.Errorf("not found: %v (exit %d)", err, exitCode(err))
	}

	out.Reset()
	if err := runClusters(&out); err != nil || !strings.Contains(out.String(), "mc-a") {
		t.Errorf("clusters: %v\n%s", err, out.String())
	}
	out.Reset()
	if err := runTemplates(&out, []string{"vm"}); err != nil || !strings.Contains(out.String(), "size=large") {
		t.Errorf("templates vm: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "(your login)  user:default/jane, group:default/ai-personas") {
		t.Errorf("templates vm lacks the owner values:\n%s", out.String())
	}
	err = runTemplates(&bytes.Buffer{}, []string{"nope"})
	if err == nil || !strings.Contains(err.Error(), `you cannot order template "nope"`) || exitCode(err) != exitCodeNotFound {
		t.Errorf("unknown template: %v (exit %d)", err, exitCode(err))
	}
}

func TestOrderNeedsServiceURL(t *testing.T) {
	setupOrderTest(t)
	t.Setenv(EnvOrdersURL, "")
	err := runClusters(&bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "--orders-url") {
		t.Errorf("err %v", err)
	}
}

func TestRenderOnlyNotify(t *testing.T) {
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		_ = json.NewEncoder(w).Encode(map[string]any{"rendered": "kind: X\n"})
	}))
	defer srv.Close()
	c := templates.NewClient(srv.URL)
	if _, err := c.RenderTemplate("vm", nil); err != nil || query != "" {
		t.Errorf("order: %q %v", query, err)
	}
	c.RenderOnly = true
	if _, err := c.RenderTemplate("vm", nil); err != nil || query != "notify=false" {
		t.Errorf("render only: %q %v", query, err)
	}
}

func TestExitCodes(t *testing.T) {
	for err, want := range map[error]int{
		errors.New("x"):                  exitCodeError,
		usagef("--x"):                    exitCodeUsage,
		&templates.APIError{Status: 401}: exitCodeDenied,
		&templates.APIError{Status: 404}: exitCodeNotFound,
		&templates.APIError{Status: 500}: exitCodeError,
	} {
		if got := exitCode(err); got != want {
			t.Errorf("%v: %d, want %d", err, got, want)
		}
	}
}

func TestOrderAutoMerge(t *testing.T) {
	f := setupOrderTest(t)
	orderCluster, orderAutoMerge = "mc-a", true

	// A rule covers it: autoMerge is sent and the order says so.
	orderParams = []string{"name=demo", "size=small"}
	var out bytes.Buffer
	if err := runOrder(&out, []string{"vm"}); err != nil {
		t.Fatal(err)
	}
	if f.created[0]["autoMerge"] != true {
		t.Errorf("request %v", f.created[0])
	}
	if !strings.Contains(out.String(), "Auto-merge: the service merges") || !strings.Contains(out.String(), "(rule personas)") {
		t.Errorf("output:\n%s", out.String())
	}

	// No rule covers it: the service's reason, exit 3 (denied).
	orderParams = []string{"name=demo", "size=large"}
	err := runOrder(&bytes.Buffer{}, []string{"vm"})
	if err == nil || !strings.Contains(err.Error(), "size=large not in [small]") || exitCode(err) != exitCodeDenied {
		t.Errorf("err %v (exit %d)", err, exitCode(err))
	}

	// Without the flag nothing is asked for.
	orderAutoMerge, orderParams = false, []string{"name=demo", "size=large"}
	if err := runOrder(&bytes.Buffer{}, []string{"vm"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.created[2]["autoMerge"]; ok {
		t.Errorf("autoMerge sent without the flag: %v", f.created[2])
	}

	// claims clusters shows the rules.
	out.Reset()
	if err := runClusters(&out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "1 rule(s)") || !strings.Contains(out.String(), "personas: group:default/ai-personas; templates vm; size=small") {
		t.Errorf("clusters:\n%s", out.String())
	}
}

func TestOrdersWatchMessages(t *testing.T) {
	setupOrderTest(t)
	var out bytes.Buffer
	if err := runOrdersWatch(&out, "ord-am"); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	// PROpen first (with the PR suffix), two new messages, Ready; the repeated
	// message is not printed again.
	if len(lines) != 4 {
		t.Fatalf("%d lines:\n%s", len(lines), out.String())
	}
	if !strings.Contains(lines[0], "(auto-merge once its checks pass)") ||
		!strings.Contains(lines[1], "auto-merge: waiting for checks: validate") || strings.Contains(lines[1], "once its checks pass") ||
		!strings.Contains(lines[2], "cannot read checks: 403") || !strings.Contains(lines[3], "Ready") {
		t.Errorf("watch:\n%s", out.String())
	}

	out.Reset()
	outputFlag = "table"
	if err := runOrdersGet(&out, "ord-am"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Conditions:\n  AutoMerge=Unknown Waiting: 403 Resource not accessible by integration") {
		t.Errorf("get:\n%s", out.String())
	}
}

func TestOrdersTeardown(t *testing.T) {
	f := setupOrderTest(t)
	teardownReason, teardownAutoMerge, teardownWait = "test done", true, true
	var out bytes.Buffer
	if err := runOrdersTeardown(&out, "ord-td"); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if len(f.teardowns) != 1 || f.teardowns[0]["reason"] != "test done" || f.teardowns[0]["autoMerge"] != true {
		t.Errorf("request %v", f.teardowns)
	}
	s := out.String()
	// Ready is not the end while the teardown runs.
	for _, want := range []string{"rule personas", "TeardownPROpen", "https://example.com/pr/9 (auto-merge once its checks pass)", "TearingDown", "Deleted"} {
		if !strings.Contains(s, want) {
			t.Errorf("output misses %q:\n%s", want, s)
		}
	}

	out.Reset()
	if err := runOrdersGet(&out, "ord-td"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Teardown:", "auto-merge rule personas, deleted", "Teardown PR:", "192.0.2.11 (gone; last seen)"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("get misses %q:\n%s", want, out.String())
		}
	}
}

func TestOrdersTeardownWithdrawn(t *testing.T) {
	setupOrderTest(t)
	teardownWait = true
	var out bytes.Buffer
	err := runOrdersTeardown(&out, "ord-wd")
	if err == nil || !strings.Contains(err.Error(), "teardown of order ord-wd withdrawn") {
		t.Fatalf("want withdrawn, got %v\n%s", err, out.String())
	}
}

func TestOrdersGetAddressNotReady(t *testing.T) {
	setupOrderTest(t)
	var out bytes.Buffer
	if err := runOrdersGet(&out, "ord-building"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "192.0.2.12 (not ready yet: phase Building; ssh may be refused until Ready)") {
		t.Errorf("get:\n%s", out.String())
	}
}

// -p keeps commas in the value (claims#168): -p clusters=a,b is one
// parameter clusters with both clusters, as for render (#83), and for
// encrypt.
func TestParamFlagKeepsCommas(t *testing.T) {
	f := setupOrderTest(t)
	if err := orderCmd.ParseFlags([]string{"-p", "name=demo", "-p", "clusters=apps-dev,oidc-test1"}); err != nil {
		t.Fatal(err)
	}
	if len(orderParams) != 2 || orderParams[1] != "clusters=apps-dev,oidc-test1" {
		t.Fatalf("order -p: %q", orderParams)
	}
	orderCluster = "mc-a"
	if err := runOrder(&bytes.Buffer{}, []string{"vm"}); err != nil {
		t.Fatal(err)
	}
	if got := f.created[0]["parameters"].(map[string]any)["clusters"]; got != "apps-dev,oidc-test1" {
		t.Errorf("clusters sent as %#v", got)
	}

	t.Cleanup(func() { encryptInlineParams = nil })
	if err := encryptCmd.ParseFlags([]string{"-p", "clusters=a,b"}); err != nil {
		t.Fatal(err)
	}
	if len(encryptInlineParams) != 1 || encryptInlineParams[0] != "clusters=a,b" {
		t.Errorf("encrypt -p: %q", encryptInlineParams)
	}
}

// A 403 of the order service is not claim-machinery-api's: no token/owner
// hint, the service's reason (fields.clusters) once, and where the rules
// are (claims#166).
func TestOrderRefusedByService(t *testing.T) {
	f := setupOrderTest(t)
	why := "clusters=oidc-test1: user:default/mcfly may not name cluster oidc-test1 on management cluster mc-a (spec.targetClusters.rules: GET /api/v1/management-clusters); leave clusters empty or ask the cluster's team"
	f.postStatus, f.postBody = 403, map[string]any{"error": why, "fields": map[string]string{"clusters": why}}
	orderCluster, orderParams = "mc-a", []string{"name=demo", "clusters=apps-dev,oidc-test1"}
	err := runOrder(&bytes.Buffer{}, []string{"vm"})
	if err == nil || exitCode(err) != exitCodeDenied {
		t.Fatalf("err %v (exit %d)", err, exitCode(err))
	}
	msg := err.Error()
	if strings.Contains(msg, "claim-machinery-api") || strings.Contains(msg, "owner") {
		t.Errorf("claim-machinery-api hint on an order service 403:\n%s", msg)
	}
	if strings.Count(msg, "may not name cluster oidc-test1") != 1 {
		t.Errorf("reason not exactly once:\n%s", msg)
	}
	if !strings.Contains(msg, "order of template vm on mc-a refused: clusters=oidc-test1") || !strings.Contains(msg, "claims clusters") {
		t.Errorf("message:\n%s", msg)
	}
	if strings.Contains(msg, `{"error"`) {
		t.Errorf("raw JSON body in the message:\n%s", msg)
	}
}

// claims clusters shows allowedKinds (#141) and targetClusters (#167); -o
// json passes the service's answer through, fields claims does not know
// included.
func TestClustersKindsAndTargetClusters(t *testing.T) {
	setupOrderTest(t)
	var out bytes.Buffer
	if err := runClusters(&out); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{
		"KINDS", "TARGET CLUSTERS",
		"Target cluster rules",
		"mc-b  abnahme-106: user:default/mcfly; clusters apps-dev; templates minio-bucket",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q:\n%s", want, got)
		}
	}
	lines := strings.Split(got, "\n")
	if f := strings.Fields(lines[1]); f[0] != "mc-a" || f[3] != "all" || !strings.Contains(lines[1], "admins only") {
		t.Errorf("mc-a row: %q", lines[1])
	}
	if f := strings.Fields(lines[2]); f[0] != "mc-b" || f[3] != "MinioBucket" || f[4] != "-" || !strings.Contains(lines[2], "1 rule(s)") {
		t.Errorf("mc-b row: %q", lines[2])
	}

	outputFlag = "json"
	out.Reset()
	if err := runClusters(&out); err != nil {
		t.Fatal(err)
	}
	var list []map[string]any
	if err := json.Unmarshal(out.Bytes(), &list); err != nil || len(list) != 2 {
		t.Fatalf("json %q: %v", out.String(), err)
	}
	if list[1]["futureField"] != "kept" || list[1]["targetClusters"] == nil || list[1]["allowedKinds"] == nil {
		t.Errorf("json does not pass the service's fields through: %v", list[1])
	}
}

// Service-set parameters never reach the order service (claims#159): -p
// refuses them with a usage error, and the form's template defaults for
// hidden ones (management_cluster) are dropped before the POST.
func TestOrderServiceParams(t *testing.T) {
	f := setupOrderTest(t)
	orderCluster, orderParams = "mc-a", []string{"name=demo", "management_cluster=mc-b"}
	err := runOrder(&bytes.Buffer{}, []string{"vm"})
	if err == nil || exitCode(err) != exitCodeUsage || !strings.Contains(err.Error(), "management_cluster") || !strings.Contains(err.Error(), "--cluster") {
		t.Fatalf("err %v (exit %d)", err, exitCode(err))
	}
	if len(f.created) != 0 {
		t.Fatalf("ordered despite a service parameter: %v", f.created)
	}

	tmpl := &templates.ClaimTemplate{Spec: templates.ClaimTemplateSpec{Parameters: []templates.Parameter{
		{Name: "name", Type: "string"},
		{Name: "management_cluster", Type: "string", Hidden: true, Default: "mc-default"},
		{Name: "order_id", Type: "string", Hidden: true, Default: "x"},
	}}}
	form := newParamForm(tmpl, map[string]any{"name": "demo"})
	got := orders.WithoutServiceParams(form.result())
	if len(got) != 1 || got["name"] != "demo" {
		t.Errorf("form sends %v", got)
	}
}

// TestOrderLifetime: --lifetime goes to the service, the expiry is shown,
// claims orders extend passes --by/--until on (machinery-order-service#30).
func TestOrderLifetime(t *testing.T) {
	f := setupOrderTest(t)
	orderCluster, orderLifetime, orderParams = "mc-a", "2d", []string{"name=demo", "size=small"}
	var out bytes.Buffer
	if err := runOrder(&out, []string{"vm"}); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if f.created[0]["lifetime"] != "2d" {
		t.Errorf("request %v", f.created[0])
	}
	if !strings.Contains(out.String(), "Expires: ") || !strings.Contains(out.String(), "(in 2d); extend it with claims orders extend ord-1") {
		t.Errorf("output:\n%s", out.String())
	}

	out.Reset()
	extendLifetime = "40d"
	if err := runOrdersExtend(&out, "ord-lt"); err == nil || !strings.Contains(err.Error(), "at the latest") {
		t.Errorf("past the limit: %v", err)
	}
	extendLifetime, extendUntil = "7d", "2027-01-01T00:00:00Z"
	if err := runOrdersExtend(&out, "ord-lt"); err == nil || !strings.Contains(err.Error(), "give one of them") {
		t.Errorf("both: %v", err)
	}
	extendLifetime, extendUntil = "", "tomorrow"
	if err := runOrdersExtend(&out, "ord-lt"); err == nil || !strings.Contains(err.Error(), "RFC 3339") {
		t.Errorf("bad until: %v", err)
	}
	extendUntil = ""
	if err := runOrdersExtend(&out, "ord-lt"); err != nil {
		t.Fatal(err)
	}
	if len(f.extends) != 2 || f.extends[0]["lifetime"] != "40d" || len(f.extends[1]) != 0 {
		t.Errorf("requests %v", f.extends)
	}
	for _, want := range []string{"Order ord-lt extended: expires ", "(in 7d)", "until 2027-01-18T10:00:00Z at the latest", "closes its teardown pull request"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "ran out") {
		t.Errorf("the stale status.expiresAt was shown:\n%s", out.String())
	}

	out.Reset()
	if err := runClusters(&out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "LIFETIME") || !strings.Contains(out.String(), "default 7d, max 30d") {
		t.Errorf("clusters:\n%s", out.String())
	}
	for in, want := range map[string]string{"168h0m0s": "7d", "36h0m0s": "1d12h", "1h30m0s": "1h30m", "30m0s": "30m", "x": "x"} {
		if got := durText(in); got != want {
			t.Errorf("durText(%s) = %s, want %s", in, got, want)
		}
	}
}
