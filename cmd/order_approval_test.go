package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeApprovals is the approval part of machinery-order-service.
type fakeApprovals struct {
	mu      sync.Mutex
	queries []string
	posts   []struct {
		path string
		body map[string]any
	}
}

func (f *fakeApprovals) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/orders", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.queries = append(f.queries, r.URL.RawQuery)
		f.mu.Unlock()
		items := []any{}
		if r.URL.Query().Get("approvable") == "true" {
			items = append(items, map[string]any{
				"metadata": map[string]any{"name": "ord-p", "creationTimestamp": "2026-12-14T08:00:00Z"},
				"spec": map[string]any{"template": "vm", "requestedBy": "user:default/dev",
					"placement": map[string]any{"managementCluster": "mc-a"}},
				"status": map[string]any{"phase": "PROpen",
					"delivery": map[string]any{"pullRequest": map[string]any{"number": 7, "url": "https://example.com/pr/7"}}},
			}, teardownItem("ord-td"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"kind": "OrderList", "items": items})
	})
	decide := func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.posts = append(f.posts, struct {
			path string
			body map[string]any
		}{r.URL.Path, body})
		f.mu.Unlock()
		switch r.PathValue("id") {
		case "ord-own":
			w.WriteHeader(403)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "you may not approve your own order on mc-a"})
			return
		case "ord-done":
			w.WriteHeader(409)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "the order was approved by user:default/pe already"})
			return
		case "ord-td":
			w.WriteHeader(202)
			_ = json.NewEncoder(w).Encode(teardownItem("ord-td"))
			return
		}
		w.WriteHeader(202)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"metadata": map[string]any{"name": r.PathValue("id")},
			"status": map[string]any{"phase": "PROpen",
				"delivery": map[string]any{"pullRequest": map[string]any{"number": 7, "url": "https://example.com/pr/7"}}},
		})
	}
	mux.HandleFunc("POST /api/v1/orders/{id}/approve", decide)
	mux.HandleFunc("POST /api/v1/orders/{id}/reject", decide)
	return mux
}

// teardownItem is an order whose teardown waits for approval
// (machinery-order-service#101).
func teardownItem(id string) map[string]any {
	return map[string]any{
		"metadata": map[string]any{"name": id, "creationTimestamp": "2026-12-14T08:00:00Z"},
		"spec": map[string]any{"template": "vm", "requestedBy": "user:default/dev",
			"placement": map[string]any{"managementCluster": "mc-a"},
			"teardown":  map[string]any{"attempt": 1, "requestedBy": "user:default/ops"}},
		"status": map[string]any{"phase": "TeardownPROpen",
			"delivery": map[string]any{"pullRequest": map[string]any{"number": 7, "url": "https://example.com/pr/7"}},
			"teardown": map[string]any{"attempt": 1,
				"delivery": map[string]any{"pullRequest": map[string]any{"number": 9, "url": "https://example.com/pr/9"}}}},
	}
}

func setupApprovalTest(t *testing.T) *fakeApprovals {
	t.Helper()
	setupOrderTest(t)
	f := &fakeApprovals{}
	srv := httptest.NewServer(f.handler())
	t.Cleanup(srv.Close)
	t.Setenv(EnvOrdersURL, srv.URL)
	approveComment, rejectReason = "", ""
	t.Cleanup(func() { approveComment, rejectReason = "", "" })
	return f
}

func TestOrdersPending(t *testing.T) {
	f := setupApprovalTest(t)
	var out bytes.Buffer
	if err := runOrdersPending(&out); err != nil {
		t.Fatal(err)
	}
	if len(f.queries) != 1 || f.queries[0] != "approvable=true" {
		t.Errorf("queries %v", f.queries)
	}
	for _, want := range []string{"ord-p", "vm", "mc-a", "PROpen", "user:default/dev", "https://example.com/pr/7", "claims orders approve <id>"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("pending misses %q:\n%s", want, out.String())
		}
	}
}

func TestOrdersApproveReject(t *testing.T) {
	f := setupApprovalTest(t)
	var out bytes.Buffer
	approveComment = "  size ok  "
	if err := runOrdersApprove(&out, "ord-p"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Approved ord-p; the service merges https://example.com/pr/7") {
		t.Errorf("approve:\n%s", out.String())
	}
	rejectReason = "wrong size"
	out.Reset()
	if err := runOrdersReject(&out, "ord-p"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Rejected ord-p") {
		t.Errorf("reject:\n%s", out.String())
	}
	if len(f.posts) != 2 ||
		f.posts[0].path != "/api/v1/orders/ord-p/approve" || f.posts[0].body["comment"] != "size ok" ||
		f.posts[1].path != "/api/v1/orders/ord-p/reject" || f.posts[1].body["reason"] != "wrong size" {
		t.Errorf("posts %+v", f.posts)
	}
	// Non-interactive: no resourceVersion, and never `by`.
	for _, p := range f.posts {
		if _, ok := p.body["resourceVersion"]; ok {
			t.Errorf("resourceVersion sent: %v", p.body)
		}
		if _, ok := p.body["by"]; ok {
			t.Errorf("by sent: %v", p.body)
		}
	}
}

func TestOrdersRejectNeedsReason(t *testing.T) {
	f := setupApprovalTest(t)
	rejectReason = "   "
	err := runOrdersReject(&bytes.Buffer{}, "ord-p")
	if err == nil || !strings.Contains(err.Error(), "--reason is required") || exitCode(err) != exitCodeUsage {
		t.Fatalf("err %v (exit %d)", err, exitCode(err))
	}
	approveComment = strings.Repeat("x", 501)
	if err := runOrdersApprove(&bytes.Buffer{}, "ord-p"); exitCode(err) != exitCodeUsage {
		t.Fatalf("long comment: %v", err)
	}
	if len(f.posts) != 0 {
		t.Errorf("service called: %+v", f.posts)
	}
}

func TestOrdersApproveRefused(t *testing.T) {
	setupApprovalTest(t)
	err := runOrdersApprove(&bytes.Buffer{}, "ord-own")
	if err == nil || err.Error() != "you may not approve order ord-own: you may not approve your own order on mc-a" {
		t.Errorf("403: %v", err)
	}
	if exitCode(err) != exitCodeDenied {
		t.Errorf("403 exit %d", exitCode(err))
	}
	// No hint about the claim-machinery-api token: this 403 is about the rules.
	if strings.Contains(err.Error(), "claim-machinery-api") {
		t.Errorf("token hint in %q", err)
	}

	err = runOrdersApprove(&bytes.Buffer{}, "ord-done")
	if err == nil || !strings.Contains(err.Error(), "order ord-done cannot be approved now: the order was approved by user:default/pe already") {
		t.Errorf("409: %v", err)
	}
	if exitCode(err) != exitCodeError {
		t.Errorf("409 exit %d", exitCode(err))
	}
}

// TestOrdersTeardownDecision: pending lists a teardown with its
// delete-claim PR; approve and reject say what they do to it.
func TestOrdersTeardownDecision(t *testing.T) {
	setupApprovalTest(t)
	var out bytes.Buffer
	if err := runOrdersPending(&out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "TeardownPROpen") || !strings.Contains(out.String(), "https://example.com/pr/9") {
		t.Errorf("pending:\n%s", out.String())
	}
	out.Reset()
	if err := runOrdersApprove(&out, "ord-td"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Approved the teardown of ord-td; the service merges https://example.com/pr/9") ||
		!strings.Contains(out.String(), "deleted") {
		t.Errorf("approve:\n%s", out.String())
	}
	rejectReason = "still needed"
	out.Reset()
	if err := runOrdersReject(&out, "ord-td"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Rejected the teardown of ord-td") || !strings.Contains(out.String(), "the order stays") {
		t.Errorf("reject:\n%s", out.String())
	}
}
