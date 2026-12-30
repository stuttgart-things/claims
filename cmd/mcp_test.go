package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// mcpSession connects a client to newMCPServer over in-memory transports,
// against the fake order service of setupOrderTest.
func mcpSession(t *testing.T) *mcp.ClientSession {
	return mcpSessionWith(t, false, nil)
}

// mcpProtocol is the protocol version test clients ask for ("" = latest).
var mcpProtocol = ""

// mcpSessionWith: clientConfirms is --confirm=client; elicit, when set, is
// the client's elicitation handler (the person answering).
func mcpSessionWith(t *testing.T, clientConfirms bool, elicit func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error)) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := newMCPServer(resolveOrderService, clientConfirms).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	var opts *mcp.ClientOptions
	if elicit != nil {
		opts = &mcp.ClientOptions{ElicitationHandler: elicit}
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, opts).Connect(ctx, ct, &mcp.ClientSessionOptions{ProtocolVersion: mcpProtocol})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// mcpCall calls a tool and decodes its structured result into out; it
// returns the text of an error result.
func mcpCall(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any, out any) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if res.IsError {
		var b strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				b.WriteString(tc.Text)
			}
		}
		return b.String()
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatalf("%s: %v in %s", name, err, raw)
	}
	return ""
}

func TestMCPTools(t *testing.T) {
	f := setupOrderTest(t)
	cs := mcpSession(t)

	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	writes := map[string]bool{"order": true, "change_order": true, "mark_message_read": true,
		"cancel_order": true, "teardown_order": true, "dismiss_order": true}
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
		if ro := tool.Annotations != nil && tool.Annotations.ReadOnlyHint; ro == writes[tool.Name] {
			t.Errorf("%s: readOnlyHint %v", tool.Name, ro)
		}
	}
	if got := strings.Join(names, ","); got != "cancel_order,change_order,dismiss_order,get_order,get_template,list_clusters,list_messages,list_orders,list_templates,mark_message_read,order,teardown_order" {
		t.Errorf("tools %s", got)
	}

	var tl mcpTemplateList
	if msg := mcpCall(t, cs, "list_templates", nil, &tl); msg != "" {
		t.Fatal(msg)
	}
	if len(tl.Templates) != 1 || tl.Templates[0].Name != "vm" || tl.Templates[0].Clusters[0].Name != "mc-a" {
		t.Errorf("list_templates %+v", tl)
	}

	// The template as the person may fill it: the fixed lab apart, never a
	// service parameter.
	var tmpl mcpTemplate
	if msg := mcpCall(t, cs, "get_template", map[string]any{"name": "vm"}, &tmpl); msg != "" {
		t.Fatal(msg)
	}
	var params []string
	for _, p := range tmpl.Parameters {
		params = append(params, p.Name)
	}
	if strings.Join(params, ",") != "name,size,disk,owner" || tmpl.Fixed["lab"] != "lab-a" {
		t.Errorf("get_template params %v fixed %v", params, tmpl.Fixed)
	}
	if msg := mcpCall(t, cs, "get_template", map[string]any{"name": "secret"}, &tmpl); !strings.Contains(msg, "may not order") {
		t.Errorf("unknown template: %q", msg)
	}
	if msg := mcpCall(t, cs, "get_template", map[string]any{}, &tmpl); msg == "" {
		t.Error("get_template without a name succeeded")
	}

	var cl mcpClusterList
	if msg := mcpCall(t, cs, "list_clusters", nil, &cl); msg != "" || len(cl.Clusters) != 2 || cl.Clusters[1].AllowedKinds[0] != "MinioBucket" {
		t.Errorf("list_clusters %q %+v", msg, cl)
	}

	// list_orders: the person's own by default.
	f.listItems = []map[string]any{{
		"metadata": map[string]any{"name": "ord-7", "creationTimestamp": "2026-12-19T10:00:00Z"},
		"spec":     map[string]any{"template": "vm", "requestedBy": "user:default/jane", "reason": "demo", "parameters": map[string]any{"name": "web"}, "placement": map[string]any{"managementCluster": "mc-a"}},
		"status": map[string]any{"phase": "Ready",
			"delivery": map[string]any{"pullRequest": map[string]any{"number": 9, "url": "https://example.com/pr/9"}},
			"usage":    map[string]any{"text": "ssh web", "parts": []any{map[string]any{"kind": "template", "text": "ssh web"}}},
			"history":  []any{map[string]any{"phase": "Ordered", "time": "2026-12-19T10:00:00Z"}}},
	}}
	var ol mcpOrderList
	if msg := mcpCall(t, cs, "list_orders", nil, &ol); msg != "" || len(ol.Orders) != 1 || ol.Orders[0].PullRequest != "https://example.com/pr/9" {
		t.Errorf("list_orders %q %+v", msg, ol)
	}
	if q := f.listQueries[len(f.listQueries)-1]; !strings.Contains(q, "mine=true") {
		t.Errorf("list_orders query %q, want mine=true", q)
	}
	_ = mcpCall(t, cs, "list_orders", map[string]any{"all_visible": true, "phase": "Ready"}, &ol)
	if q := f.listQueries[len(f.listQueries)-1]; strings.Contains(q, "mine=true") || !strings.Contains(q, "phase=Ready") {
		t.Errorf("list_orders all_visible query %q", q)
	}

	var o mcpOrder
	if msg := mcpCall(t, cs, "get_order", map[string]any{"id": "ord-7"}, &o); msg != "" {
		t.Fatal(msg)
	}
	if o.Phase != "Ready" || o.Reason != "demo" || o.Parameters["name"] != "web" || o.Usage == nil || o.Usage.Parts[0].Text != "ssh web" || len(o.History) != 1 {
		t.Errorf("get_order %+v", o)
	}
	if msg := mcpCall(t, cs, "get_order", map[string]any{"id": "ord-missing"}, &o); !strings.Contains(msg, "not found") {
		t.Errorf("missing order: %q", msg)
	}

	// No tool but order orders.
	if len(f.created) != 0 {
		t.Errorf("a read tool ordered: %v", f.created)
	}
}

// Without an order service URL every tool answers with the fix, and the
// server keeps running.
func TestMCPNoOrderService(t *testing.T) {
	setupOrderTest(t)
	t.Setenv(EnvOrdersURL, "")
	t.Setenv("CLAIMS_CONFIG_FILE", t.TempDir()+"/none.yaml")
	cs := mcpSession(t)
	var tl mcpTemplateList
	if msg := mcpCall(t, cs, "list_templates", nil, &tl); !strings.Contains(msg, "no machinery-order-service URL") {
		t.Errorf("got %q", msg)
	}
}

// order asks the person itself (elicitation) and orders only on accept
// (claims#159: a model drafts, a person submits).
func TestMCPOrderConfirm(t *testing.T) {
	// The latest protocol answers the question in a retry of the call
	// (SEP-2322); older clients get an elicitation request mid-call.
	for _, v := range []string{"", "2025-06-18"} {
		t.Run("protocol "+v, func(t *testing.T) {
			mcpProtocol = v
			t.Cleanup(func() { mcpProtocol = "" })
			testMCPOrderConfirm(t)
		})
	}
}

func testMCPOrderConfirm(t *testing.T) {
	f := setupOrderTest(t)
	var asked []string
	answer := "decline"
	cs := mcpSessionWith(t, false, func(_ context.Context, r *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
		asked = append(asked, r.Params.Message)
		return &mcp.ElicitResult{Action: answer}, nil
	})
	args := map[string]any{"template": "vm", "reason": "demo for the team",
		"parameters": map[string]any{"name": "web", "size": "small", "disk": "100"}}

	var o mcpOrderSummary
	if msg := mcpCall(t, cs, "order", args, &o); !strings.Contains(msg, "did not confirm") {
		t.Fatalf("declined: %q", msg)
	}
	if len(f.created) != 0 || len(asked) != 1 {
		t.Fatalf("declined order sent (%d) or not asked (%d)", len(f.created), len(asked))
	}
	// The person sees what is ordered: cluster (the only one), reason,
	// parameters as sent (disk is inactive for size small), the fixed lab not.
	for _, want := range []string{"Order vm on mc-a?", "Reason: demo for the team", "name: web", "size: small", "pull request"} {
		if !strings.Contains(asked[0], want) {
			t.Errorf("confirmation lacks %q:\n%s", want, asked[0])
		}
	}
	if strings.Contains(asked[0], "disk") {
		t.Errorf("confirmation shows the inactive disk:\n%s", asked[0])
	}

	answer = "accept"
	if msg := mcpCall(t, cs, "order", args, &o); msg != "" {
		t.Fatal(msg)
	}
	if o.ID != "ord-1" || len(f.created) != 1 {
		t.Fatalf("order %+v, created %d", o, len(f.created))
	}
	got := f.created[0]
	p := got["parameters"].(map[string]any)
	if got["managementCluster"] != "mc-a" || got["reason"] != "demo for the team" || got["autoMerge"] != nil || p["name"] != "web" || p["disk"] != nil {
		t.Errorf("request %v", got)
	}
	if f.auth[0] != "Bearer test-token" {
		t.Errorf("auth %q", f.auth[0])
	}
}

// Drafts the server refuses before asking anyone.
func TestMCPOrderRefused(t *testing.T) {
	f := setupOrderTest(t)
	asked := 0
	cs := mcpSessionWith(t, false, func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
		asked++
		return &mcp.ElicitResult{Action: "accept"}, nil
	})
	for name, tc := range map[string]struct {
		args map[string]any
		want string
	}{
		"no reason":      {map[string]any{"template": "vm", "parameters": map[string]any{"name": "web"}}, `missing properties: ["reason"]`},
		"service param":  {map[string]any{"template": "vm", "reason": "x", "parameters": map[string]any{"name": "web", "management_cluster": "mc-b"}}, "set by the order service"},
		"unknown param":  {map[string]any{"template": "vm", "reason": "x", "parameters": map[string]any{"name": "web", "cpu": 4}}, "no parameter cpu"},
		"missing":        {map[string]any{"template": "vm", "reason": "x"}, "missing required parameters: name"},
		"wrong cluster":  {map[string]any{"template": "vm", "reason": "x", "management_cluster": "mc-b", "parameters": map[string]any{"name": "web"}}, "it can on: mc-a"},
		"not in catalog": {map[string]any{"template": "secret", "reason": "x"}, "may not order"},
		"no template":    {map[string]any{"reason": "x"}, `missing properties: ["template"]`},
	} {
		t.Run(name, func(t *testing.T) {
			var o mcpOrderSummary
			if msg := mcpCall(t, cs, "order", tc.args, &o); !strings.Contains(msg, tc.want) {
				t.Errorf("got %q, want %q", msg, tc.want)
			}
		})
	}
	if asked != 0 || len(f.created) != 0 {
		t.Errorf("asked %d, created %d", asked, len(f.created))
	}

	// The service's refusal passes through as the tool error.
	f.postStatus, f.postBody = 403, map[string]any{"error": "forbidden: template orderRoles"}
	var o mcpOrderSummary
	if msg := mcpCall(t, cs, "order", map[string]any{"template": "vm", "reason": "x", "parameters": map[string]any{"name": "web"}}, &o); !strings.Contains(msg, "orderRoles") {
		t.Errorf("service refusal: %q", msg)
	}
}

// A client without elicitation cannot confirm: refused, unless
// --confirm=client hands the confirmation to the client.
func TestMCPOrderWithoutElicitation(t *testing.T) {
	f := setupOrderTest(t)
	args := map[string]any{"template": "vm", "reason": "x", "parameters": map[string]any{"name": "web"}}
	var o mcpOrderSummary
	if msg := mcpCall(t, mcpSession(t), "order", args, &o); !strings.Contains(msg, "--confirm=client") {
		t.Errorf("got %q", msg)
	}
	if len(f.created) != 0 {
		t.Fatal("ordered without a confirmation")
	}
	if msg := mcpCall(t, mcpSessionWith(t, true, nil), "order", args, &o); msg != "" || len(f.created) != 1 {
		t.Errorf("--confirm=client: %q, created %d", msg, len(f.created))
	}
}

// A confirmation counts only for the order it was asked for: a client that
// retries with other values after the person said yes gets a refusal.
func TestMCPOrderConfirmBound(t *testing.T) {
	f := setupOrderTest(t)
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := newMCPServer(resolveOrderService, false).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, &mcp.ClientOptions{
		MultiRoundTrip: &mcp.MultiRoundTripOptions{Disabled: true},
		ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			return &mcp.ElicitResult{Action: "accept"}, nil
		},
	}).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })

	args := map[string]any{"template": "vm", "reason": "x", "parameters": map[string]any{"name": "web"}}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "order", Arguments: args})
	if err != nil || !res.NeedsInput() || res.RequestState == "" {
		t.Fatalf("first call: %v %+v", err, res)
	}
	yes := mcp.InputResponseMap{"confirm": &mcp.ElicitResult{Action: "accept"}}
	other := map[string]any{"template": "vm", "reason": "x", "parameters": map[string]any{"name": "web", "size": "large"}}
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "order", Arguments: other, InputResponses: yes, RequestState: res.RequestState})
	if err != nil || !res.IsError || len(f.created) != 0 {
		t.Fatalf("changed values ordered: %v %+v (created %d)", err, res, len(f.created))
	}
	if txt := res.Content[0].(*mcp.TextContent).Text; !strings.Contains(txt, "does not match") {
		t.Errorf("got %q", txt)
	}
}

func TestMCPMessages(t *testing.T) {
	f := setupOrderTest(t)
	cs := mcpSession(t)
	var ml mcpMessageList
	if msg := mcpCall(t, cs, "list_messages", map[string]any{"unread": true}, &ml); msg != "" || len(ml.Messages) != 1 || ml.Messages[0].OrderID != "ord-7" {
		t.Fatalf("list_messages %q %+v", msg, ml)
	}
	if q := f.msgQueries[0]; q != "unread=true" {
		t.Errorf("query %q", q)
	}
	var m struct {
		Read bool `json:"read"`
	}
	if msg := mcpCall(t, cs, "mark_message_read", map[string]any{"id": "ord-7-2"}, &m); msg != "" || !m.Read {
		t.Errorf("mark_message_read %q %+v", msg, m)
	}
	if msg := mcpCall(t, cs, "mark_message_read", map[string]any{"id": "nope"}, &m); !strings.Contains(msg, "not found") {
		t.Errorf("unknown message: %q", msg)
	}
}

// change_order (machinery-order-service#67): checked against the order and
// its template, confirmed by the person with current and new values, sent
// with the resourceVersion read after the yes; never auto-merged.
func TestMCPChangeOrder(t *testing.T) {
	f := setupOrderTest(t)
	var asked []string
	answer := "decline"
	cs := mcpSessionWith(t, false, func(_ context.Context, r *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
		asked = append(asked, r.Params.Message)
		return &mcp.ElicitResult{Action: answer}, nil
	})
	args := map[string]any{"id": "ord-ch", "reason": "needs more memory", "parameters": map[string]any{"size": "large"}}

	for name, tc := range map[string]struct {
		args map[string]any
		want string
	}{
		"unchangeable": {map[string]any{"id": "ord-ch", "reason": "x", "parameters": map[string]any{"name": "other"}}, "name cannot be changed (changeable: size)"},
		"same value":   {map[string]any{"id": "ord-ch", "reason": "x", "parameters": map[string]any{"size": "medium"}}, "size is medium already"},
		"service":      {map[string]any{"id": "ord-ch", "reason": "x", "parameters": map[string]any{"order_id": "x"}}, "set by the order service"},
		"not ready":    {map[string]any{"id": "ord-building", "reason": "x", "parameters": map[string]any{"size": "large"}}, "only a Ready order"},
		"no reason":    {map[string]any{"id": "ord-ch", "reason": " ", "parameters": map[string]any{"size": "large"}}, "reason is required"},
		"bad reboot":   {map[string]any{"id": "ord-ch", "reason": "x", "parameters": map[string]any{"size": "large"}, "reboot": "later"}, "--reboot"},
	} {
		t.Run(name, func(t *testing.T) {
			var o mcpOrderSummary
			if msg := mcpCall(t, cs, "change_order", tc.args, &o); !strings.Contains(msg, tc.want) {
				t.Errorf("got %q, want %q", msg, tc.want)
			}
		})
	}
	if len(asked) != 0 {
		t.Fatalf("asked for a refused draft: %q", asked)
	}

	var o mcpOrderSummary
	if msg := mcpCall(t, cs, "change_order", args, &o); !strings.Contains(msg, "did not confirm the change") {
		t.Fatalf("declined: %q", msg)
	}
	if len(f.changes) != 0 || len(asked) != 1 {
		t.Fatalf("declined change sent (%d) or not asked (%d)", len(f.changes), len(asked))
	}
	for _, want := range []string{"Change order ord-ch?\nsize: medium -> large\nReason: needs more memory\n", "size: medium -> large", "Reason: needs more memory", "VM restarts and grows its filesystems this evening"} {
		if !strings.Contains(asked[0], want) {
			t.Errorf("confirmation lacks %q:\n%s", want, asked[0])
		}
	}
	answer = "accept"
	var res mcpChangeResult
	if msg := mcpCall(t, cs, "change_order", args, &res); msg != "" {
		t.Fatal(msg)
	}
	// the change PR and the phase after the request, not the order's PR (#122)
	if res.ChangePullRequest != "https://example.com/pr/12" || res.Phase != "ChangePROpen" || res.Attempt != 2 {
		t.Errorf("change_order answered %+v", res)
	}
	got := f.changes[0]
	if p := got["parameters"].(map[string]any); p["size"] != "large" || got["autoMerge"] != nil || got["resourceVersion"] != "42" || got["reason"] != "needs more memory" || got["reboot"] != nil {
		t.Errorf("request %v", got)
	}
	// reboot now: in the request and in what the person confirms
	f.mu.Lock()
	f.changes, f.chGets = nil, 0 // the fake's order is Ready again
	f.mu.Unlock()
	nowArgs := map[string]any{"id": "ord-ch", "reason": "needs more memory", "parameters": map[string]any{"size": "large"}, "reboot": "now"}
	if msg := mcpCall(t, cs, "change_order", nowArgs, &o); msg != "" {
		t.Fatal(msg)
	}
	noneArgs := map[string]any{"id": "ord-ch", "reason": "x", "parameters": map[string]any{"size": "large"}, "reboot": "none"}
	f.mu.Lock()
	f.changes, f.chGets = nil, 0
	f.mu.Unlock()
	if msg := mcpCall(t, cs, "change_order", noneArgs, &o); msg != "" {
		t.Fatal(msg)
	}
	if !strings.Contains(asked[len(asked)-1], "The service does not restart the VM: restart it and grow its filesystems yourself") {
		t.Errorf("reboot none text:\n%s", asked[len(asked)-1])
	}
	f.mu.Lock()
	f.changes, f.chGets = nil, 0
	f.mu.Unlock()
	if msg := mcpCall(t, cs, "change_order", nowArgs, &o); msg != "" {
		t.Fatal(msg)
	}
	if got := f.changes[len(f.changes)-1]; got["reboot"] != "now" || !strings.Contains(asked[len(asked)-1], "right after the merge") {
		t.Errorf("reboot now: %v\n%s", got, asked[len(asked)-1])
	}

	// get_order shows what it is built with now and the change.
	var full mcpOrder
	if msg := mcpCall(t, cs, "get_order", map[string]any{"id": "ord-ch"}, &full); msg != "" {
		t.Fatal(msg)
	}
	if full.CurrentParameters["size"] != "medium" || full.Change == nil || full.Change.Attempt != 2 || full.Change.Parameters["size"] != "large" {
		t.Errorf("get_order %+v change %+v", full.CurrentParameters, full.Change)
	}
	var tmpl mcpTemplate
	if msg := mcpCall(t, cs, "get_template", map[string]any{"name": "vm"}, &tmpl); msg != "" {
		t.Fatal(msg)
	}
	for _, p := range tmpl.Parameters {
		if (p.Name == "size") != p.Changeable {
			t.Errorf("%s changeable %v", p.Name, p.Changeable)
		}
	}
}

// mcpOrderIn is an order of the fake service in a phase, with a
// resourceVersion, for cancel/teardown/dismiss.
func mcpOrderIn(id, phase string) map[string]any {
	return map[string]any{
		"metadata": map[string]any{"name": id, "resourceVersion": "rv-" + id},
		"spec":     map[string]any{"template": "vm", "parameters": map[string]any{"name": "web"}, "placement": map[string]any{"managementCluster": "mc-a"}},
		"status": map[string]any{"phase": phase,
			"delivery": map[string]any{"pullRequest": map[string]any{"number": 9, "url": "https://example.com/pr/9"}},
			"xrRef":    map[string]any{"kind": "NativeProxmoxVM", "name": "web"}},
	}
}

// cancel_order, teardown_order and dismiss_order ask the person like order
// does, send the order's resourceVersion, and refuse phases the service
// would refuse before anyone is asked (claims#159).
func TestMCPOrderActions(t *testing.T) {
	for _, v := range []string{"", "2025-06-18"} {
		t.Run("protocol "+v, func(t *testing.T) {
			mcpProtocol = v
			t.Cleanup(func() { mcpProtocol = "" })
			testMCPOrderActions(t)
		})
	}
}

func testMCPOrderActions(t *testing.T) {
	f := setupOrderTest(t)
	f.listItems = []map[string]any{
		mcpOrderIn("ord-open", "PROpen"), mcpOrderIn("ord-ready", "Ready"),
		mcpOrderIn("ord-failed", "Failed"), mcpOrderIn("ord-gone", "Deleted"),
		mcpOrderIn("ord-wait", "WaitingForCapacity"),
	}
	var asked []string
	answer := "decline"
	cs := mcpSessionWith(t, false, func(_ context.Context, r *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
		asked = append(asked, r.Params.Message)
		return &mcp.ElicitResult{Action: answer}, nil
	})
	sent := func() int { return len(f.actions) + len(f.teardowns) }

	for _, tc := range []struct {
		tool, id, reason, want string
	}{
		{"cancel_order", "ord-open", "", "Cancel order ord-open?\nweb, PROpen, mc-a\nNothing is built, its PR is closed."},
		{"teardown_order", "ord-ready", "test done", "Delete web and its data?\nReason: test done\nord-ready, Ready, mc-a"},
		{"dismiss_order", "ord-failed", "", "Dismiss order ord-failed?\nweb, Failed, mc-a\nIt is hidden from the order lists."},
	} {
		args := mcpActionArgs(tc.tool, tc.id, tc.reason)
		var o mcpOrderSummary
		answer = "decline"
		if msg := mcpCall(t, cs, tc.tool, args, &o); !strings.Contains(msg, "did not confirm") {
			t.Errorf("%s declined: %q", tc.tool, msg)
		}
		if sent() != 0 {
			t.Fatalf("%s sent despite decline", tc.tool)
		}
		// Clients show three short lines: they say it all, the details
		// follow, no blank lines (claims#182, claims#186).
		last := asked[len(asked)-1]
		if !strings.HasPrefix(last, tc.want+"\n") || !strings.Contains(last, "Kind: NativeProxmoxVM, template: vm\nPull request: https://example.com/pr/9") || strings.Contains(last, "\n\n") {
			t.Errorf("%s asked:\n%s", tc.tool, last)
		}
	}

	answer = "accept"
	var o mcpOrderSummary
	if msg := mcpCall(t, cs, "cancel_order", map[string]any{"id": "ord-open"}, &o); msg != "" {
		t.Fatal(msg)
	}
	if msg := mcpCall(t, cs, "dismiss_order", map[string]any{"id": "ord-failed", "reason": "test"}, &o); msg != "" || o.Phase != "Dismissed" {
		t.Fatalf("dismiss %q %+v", msg, o)
	}
	if msg := mcpCall(t, cs, "teardown_order", map[string]any{"id": "ord-ready", "reason": "test done"}, &o); msg != "" {
		t.Fatal(msg)
	}
	if len(f.actions) != 2 || f.actions[0]["action"] != "cancel" || f.actions[1]["action"] != "dismiss" {
		t.Fatalf("actions %v", f.actions)
	}
	if b := f.actions[0]["body"].(map[string]any); b["resourceVersion"] != "rv-ord-open" {
		t.Errorf("cancel body %v", b)
	}
	if b := f.actions[1]["body"].(map[string]any); b["resourceVersion"] != "rv-ord-failed" || b["reason"] != "test" {
		t.Errorf("dismiss body %v", b)
	}
	if len(f.teardowns) != 1 || f.teardowns[0]["resourceVersion"] != "rv-ord-ready" || f.teardowns[0]["reason"] != "test done" || f.teardowns[0]["autoMerge"] != nil {
		t.Errorf("teardown body %v", f.teardowns)
	}

	// An order that waits for capacity is not merged either.
	if msg := mcpCall(t, cs, "cancel_order", map[string]any{"id": "ord-wait"}, &o); msg != "" || len(f.actions) != 3 {
		t.Fatalf("cancel a waiting order: %q, actions %v", msg, f.actions)
	}

	// Refused before anyone is asked.
	n, s := len(asked), sent()
	for _, tc := range []struct {
		tool, id, reason, want string
	}{
		{"cancel_order", "ord-ready", "", "teardown_order"},
		{"teardown_order", "ord-open", "x", "cancel_order"},
		{"teardown_order", "ord-gone", "x", "nothing to tear down"},
		{"teardown_order", "ord-ready", "", "reason is required"},
		{"dismiss_order", "ord-ready", "", "only Failed or Cancelled orders can be dismissed; tear it down to remove what it built (teardown_order)"},
		{"dismiss_order", "ord-open", "", "only Failed or Cancelled orders can be dismissed; cancel it first (cancel_order)"},
		{"cancel_order", "ord-missing", "", "not found"},
	} {
		if msg := mcpCall(t, cs, tc.tool, mcpActionArgs(tc.tool, tc.id, tc.reason), &o); !strings.Contains(msg, tc.want) {
			t.Errorf("%s %s: %q, want %q", tc.tool, tc.id, msg, tc.want)
		}
	}
	// The service takes no reason for a cancel: refused, not dropped (claims#183).
	if msg := mcpCall(t, cs, "cancel_order", map[string]any{"id": "ord-open", "reason": "x"}, &o); !strings.Contains(msg, "reason") {
		t.Errorf("cancel with a reason: %q", msg)
	}
	if len(asked) != n || sent() != s {
		t.Errorf("refusals asked %d / sent %d", len(asked)-n, sent()-s)
	}
}

// mcpActionArgs are the arguments of an order action; a cancel takes no reason.
func mcpActionArgs(tool, id, reason string) map[string]any {
	args := map[string]any{"id": id}
	if tool != "cancel_order" {
		args["reason"] = reason
	}
	return args
}

// A yes for one order does not cancel another.
func TestMCPOrderActionBound(t *testing.T) {
	f := setupOrderTest(t)
	f.listItems = []map[string]any{mcpOrderIn("ord-a", "PROpen"), mcpOrderIn("ord-b", "PROpen")}
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := newMCPServer(resolveOrderService, false).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, &mcp.ClientOptions{
		MultiRoundTrip: &mcp.MultiRoundTripOptions{Disabled: true},
		ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			return &mcp.ElicitResult{Action: "accept"}, nil
		},
	}).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "cancel_order", Arguments: map[string]any{"id": "ord-a"}})
	if err != nil || !res.NeedsInput() {
		t.Fatalf("first call: %v %+v", err, res)
	}
	yes := mcp.InputResponseMap{"confirm": &mcp.ElicitResult{Action: "accept"}}
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "cancel_order", Arguments: map[string]any{"id": "ord-b"}, InputResponses: yes, RequestState: res.RequestState})
	if err != nil || !res.IsError || len(f.actions) != 0 {
		t.Fatalf("other order cancelled: %v %+v (%v)", err, res, f.actions)
	}
}

// The service writes the live status of an order while the dialog is open:
// a new resourceVersion alone does not void the yes, a real change does
// (claims#185).
func TestMCPOrderActionMoved(t *testing.T) {
	for _, v := range []string{"", "2025-06-18"} {
		for _, tc := range []struct{ tool, phase, other string }{
			{"cancel_order", "PROpen", "Placed"},
			{"teardown_order", "Ready", "Failed"},
			{"dismiss_order", "Failed", "Cancelled"},
		} {
			for name, move := range map[string]struct {
				do      func(o map[string]any)
				refused bool
			}{
				"status write": {func(o map[string]any) {}, false},
				"spec":         {func(o map[string]any) { o["metadata"].(map[string]any)["generation"] = 2 }, true},
				"phase":        {func(o map[string]any) { o["status"].(map[string]any)["phase"] = tc.other }, true},
			} {
				t.Run(tc.tool+" "+name+" "+v, func(t *testing.T) {
					mcpProtocol = v
					t.Cleanup(func() { mcpProtocol = "" })
					f := setupOrderTest(t)
					f.listItems = []map[string]any{mcpOrderIn("ord-x", tc.phase)}
					f.listItems[0]["metadata"].(map[string]any)["generation"] = 1
					cs := mcpSessionWith(t, false, func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
						f.mu.Lock()
						defer f.mu.Unlock()
						f.listItems[0]["metadata"].(map[string]any)["resourceVersion"] = "rv-new"
						move.do(f.listItems[0])
						return &mcp.ElicitResult{Action: "accept"}, nil
					})
					var o mcpOrderSummary
					msg := mcpCall(t, cs, tc.tool, mcpActionArgs(tc.tool, "ord-x", "test done"), &o)
					var sent []map[string]any
					sent = append(sent, f.teardowns...)
					for _, a := range f.actions {
						sent = append(sent, a["body"].(map[string]any))
					}
					if move.refused {
						if !strings.Contains(msg, "does not match this request") || len(sent) != 0 {
							t.Errorf("moved order: %q, sent %v", msg, sent)
						}
						return
					}
					if msg != "" || len(sent) != 1 || sent[0]["resourceVersion"] != "rv-new" {
						t.Errorf("status write: %q, sent %v", msg, sent)
					}
				})
			}
		}
	}
}

func TestOrdersDismiss(t *testing.T) {
	f := setupOrderTest(t)
	dismissReason = "test order"
	t.Cleanup(func() { dismissReason = "" })
	var out bytes.Buffer
	if err := runOrdersDismiss(&out, "ord-failed"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "ord-failed is Dismissed") || len(f.actions) != 1 || f.actions[0]["body"].(map[string]any)["reason"] != "test order" {
		t.Errorf("out %q actions %v", out.String(), f.actions)
	}
}
