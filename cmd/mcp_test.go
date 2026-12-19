package cmd

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// mcpSession connects a client to newMCPServer over in-memory transports,
// against the fake order service of setupOrderTest.
func mcpSession(t *testing.T) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := newMCPServer(resolveOrderService).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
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
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s is not marked read-only", tool.Name)
		}
	}
	if got := strings.Join(names, ","); got != "get_order,get_template,list_clusters,list_orders,list_templates" {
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

	// Every call carried the person's token; nothing was ordered.
	if len(f.created) != 0 {
		t.Errorf("the read-only server ordered: %v", f.created)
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
