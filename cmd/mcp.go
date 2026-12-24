package cmd

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/stuttgart-things/claims/internal/orders"
	"github.com/stuttgart-things/claims/internal/templates"
)

// claims mcp (claims#158, tracking #159): a local MCP server on stdio, so an
// agent (Claude Code, ...) can read the order service's catalog and follow
// orders with the login of the person who runs it. The service decides what
// that person may see; claims mcp adds no rules of its own.
//
// A model only ever drafts an order: the order tool asks the person itself
// (MCP elicitation) before anything is sent, unless --confirm=client hands
// that to the client's tool approval. The same for change_order (a change of
// a Ready order, machinery-order-service#67) and for cancel_order,
// teardown_order and dismiss_order, which also pin the order's
// resourceVersion: an order that moved before the yes is refused (409).
// No auto-merge.
//
// stdout belongs to the MCP protocol: nothing else may be written there.
// Warnings go to stderr (warnOut).

var mcpCmd = &cobra.Command{
	Use:     "mcp",
	GroupID: groupClaims,
	Short:   "Run a local MCP server (stdio) for agents: templates, clusters and orders",
	Long: `Run a local MCP server on stdin/stdout, so an agent can read the order
service's template catalog and follow your orders, with your login:

  claude mcp add claims -- claims mcp

The agent sees exactly what you see (role profile, orderRoles, your orders).
Log in first with claims login; the server refreshes the token itself.

Tools: list_templates, get_template, list_clusters, list_orders, get_order,
order, change_order, cancel_order, teardown_order, dismiss_order,
list_messages, mark_message_read.

order, change_order, cancel_order, teardown_order and dismiss_order ask you
themselves before anything is sent (MCP
elicitation): the agent drafts, you confirm. A client that cannot ask (no elicitation) gets a refusal,
unless you start the server with --confirm=client, which leaves the
confirmation to the client's tool approval. An order, a change or a teardown
only opens a pull request, never with auto-merge.`,
	Args: cobra.NoArgs,
	RunE: func(c *cobra.Command, _ []string) error {
		if mcpConfirm != "server" && mcpConfirm != "client" {
			return usagef("--confirm must be server or client, not %q", mcpConfirm)
		}
		return runMCP(c.Context(), &mcp.StdioTransport{})
	},
}

// mcpConfirm is --confirm: "server" (elicitation) or "client".
var mcpConfirm = "server"

func init() {
	addOrderServiceFlags(mcpCmd)
	mcpCmd.Flags().StringVar(&mcpConfirm, "confirm", "server", "who confirms an order: server (asks you via MCP elicitation) or client (the client's tool approval)")
	rootCmd.AddCommand(mcpCmd)
}

func runMCP(ctx context.Context, t mcp.Transport) error {
	if ctx == nil {
		ctx = context.Background()
	}
	return newMCPServer(resolveOrderService, mcpConfirm == "client").Run(ctx, t)
}

// newMCPServer registers the tools. resolve is called per tool call, so a
// claims login after the start takes effect without a restart.
// clientConfirms leaves the confirmation of an order to the client.
func newMCPServer(resolve func() (*orderService, error), clientConfirms bool) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "claims", Version: version}, nil)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_templates",
		Description: "List the claim templates the logged-in person may order, with the management clusters that take each one.",
		Annotations: ro,
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, mcpTemplateList, error) {
		svc, err := resolve()
		if err != nil {
			return nil, mcpTemplateList{}, err
		}
		list, err := svc.catalog.Templates()
		if err != nil {
			return nil, mcpTemplateList{}, err
		}
		out := mcpTemplateList{Templates: make([]mcpTemplateSummary, 0, len(list))}
		for _, t := range list {
			out.Templates = append(out.Templates, mcpTemplateSummary{
				Name:        t.Template.Metadata.Name,
				Title:       t.Template.Metadata.Title,
				Description: t.Template.Metadata.Description,
				Tags:        t.Template.Metadata.Tags,
				Clusters:    mcpClusters(t.Clusters),
			})
		}
		return nil, out, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "get_template",
		Description: "Show one template's parameters as the logged-in person may fill them (role profile applied) and the management clusters that take it. " +
			"Parameters the service or the role profile sets are not listed. A value must match pattern and, where given, profilePattern (the person's role limit).",
		Annotations: ro,
	}, func(_ context.Context, _ *mcp.CallToolRequest, in mcpNameInput) (*mcp.CallToolResult, mcpTemplate, error) {
		svc, err := resolve()
		if err != nil {
			return nil, mcpTemplate{}, err
		}
		t, err := svc.catalog.Template(in.Name)
		if err != nil {
			return nil, mcpTemplate{}, err
		}
		return nil, mcpTemplateFrom(t), nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_clusters",
		Description: "List the management clusters of the order service: lab, cordoned, the XR kinds each takes.",
		Annotations: ro,
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, mcpClusterList, error) {
		svc, err := resolve()
		if err != nil {
			return nil, mcpClusterList{}, err
		}
		list, err := svc.client.Clusters()
		if err != nil {
			return nil, mcpClusterList{}, err
		}
		out := mcpClusterList{Clusters: make([]mcpClusterInfo, 0, len(list))}
		for _, c := range list {
			out.Clusters = append(out.Clusters, mcpClusterInfo{
				Name: c.Name, Lab: c.Lab, Cordoned: c.Cordoned, AllowedKinds: c.AllowedKinds,
			})
		}
		return nil, out, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_orders",
		Description: "List orders, newest first: by default the logged-in person's own. Set all_visible for every order the person may see.",
		Annotations: ro,
	}, func(_ context.Context, _ *mcp.CallToolRequest, in mcpListInput) (*mcp.CallToolResult, mcpOrderList, error) {
		svc, err := resolve()
		if err != nil {
			return nil, mcpOrderList{}, err
		}
		list, err := svc.client.List(orders.ListOptions{
			Mine: !in.AllVisible, Phase: in.Phase, Cluster: in.Cluster, All: in.IncludeDismissed,
		})
		if err != nil {
			return nil, mcpOrderList{}, err
		}
		out := mcpOrderList{Orders: make([]mcpOrderSummary, 0, len(list))}
		for _, o := range list {
			out.Orders = append(out.Orders, mcpOrderSummaryFrom(o))
		}
		return nil, out, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "get_order",
		Description: "Show one order: phase, pull request, what it built, its history and, once Ready, the usage text (Markdown, by part). " +
			"Usage texts never contain secrets, only where they are.",
		Annotations: ro,
	}, func(_ context.Context, _ *mcp.CallToolRequest, in mcpOrderInput) (*mcp.CallToolResult, mcpOrder, error) {
		svc, err := resolve()
		if err != nil {
			return nil, mcpOrder{}, err
		}
		o, err := svc.client.Get(in.ID)
		if err != nil {
			return nil, mcpOrder{}, err
		}
		return nil, mcpOrderFrom(o), nil
	})

	no := false
	mcp.AddTool(s, &mcp.Tool{
		Name: "order",
		Description: "Order a template on a management cluster. Opens a pull request that a person merges; never auto-merges. " +
			"Before anything is sent the person is asked to confirm the order (template, cluster, parameters, reason). " +
			"Call get_template first: pass only its parameters, never order_id, management_cluster, source_path, environment_config or requested_by. " +
			"Ask the person for values you cannot derive instead of guessing.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &no},
	}, func(ctx context.Context, req *mcp.CallToolRequest, in mcpOrderRequest) (*mcp.CallToolResult, mcpOrderSummary, error) {
		svc, err := resolve()
		if err != nil {
			return nil, mcpOrderSummary{}, err
		}
		create, summary, err := mcpPrepareOrder(svc, in)
		if err != nil {
			return nil, mcpOrderSummary{}, err
		}
		if !clientConfirms {
			ask, err := mcpConfirmOrder(req, create, summary)
			if ask != nil || err != nil {
				return ask, mcpOrderSummary{}, err
			}
		}
		o, err := svc.client.Create(create)
		if err != nil {
			return nil, mcpOrderSummary{}, refusedOrder(create, err)
		}
		return nil, mcpOrderSummaryFrom(o), nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "change_order",
		Description: "Change parameters of a Ready order (e.g. a VM's size). Only parameters its template marks changeable " +
			"(get_template: changeable) and only the ones that change. Opens a change-claim pull request that a person or an approver merges; never auto-merges. " +
			"Before anything is sent the person is asked to confirm the change (current and new values, reason). Merging it may restart a VM.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &no},
	}, func(ctx context.Context, req *mcp.CallToolRequest, in mcpChangeRequest) (*mcp.CallToolResult, mcpChangeResult, error) {
		svc, err := resolve()
		if err != nil {
			return nil, mcpChangeResult{}, err
		}
		o, change, text, err := mcpPrepareChange(svc, in)
		if err != nil {
			return nil, mcpChangeResult{}, err
		}
		if !clientConfirms {
			ask, err := mcpAskConfirm(req, confirmOrderState("change", o, text, change), text, "a change", "nothing was changed",
				"claims orders change", errChangeNotConfirmed)
			if ask != nil || err != nil {
				return ask, mcpChangeResult{}, err
			}
		}
		change.ResourceVersion = o.Metadata.ResourceVersion
		o, err = svc.client.Change(in.ID, change)
		if err != nil {
			return nil, mcpChangeResult{}, err
		}
		return nil, mcpChangeResultFrom(ctx, svc.client, o), nil
	})

	yes := true
	mcp.AddTool(s, &mcp.Tool{
		Name: "cancel_order",
		Description: "Withdraw an order before its pull request is merged (phase Ordered, Placed or PROpen): the service closes the PR and the order ends Cancelled. " +
			"A merged order cannot be cancelled; use teardown_order. Before anything is sent the person is asked to confirm. " +
			"The answer may still show the phase before the cancel: follow it with get_order until it is Cancelled. The service keeps no reason for a cancel.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &yes, IdempotentHint: true},
	}, func(_ context.Context, req *mcp.CallToolRequest, in mcpCancelInput) (*mcp.CallToolResult, mcpOrderSummary, error) {
		svc, err := resolve()
		if err != nil {
			return nil, mcpOrderSummary{}, err
		}
		o, err := mcpActionTarget(svc, mcpOrderActionInput{ID: in.ID}, "cancel")
		if err != nil {
			return nil, mcpOrderSummary{}, err
		}
		body := orders.CancelRequest{}
		if !clientConfirms {
			text := mcpCancelText(o, in.ID)
			ask, err := mcpAskConfirm(req, confirmOrderState("cancel", o, text, body), text, "a cancel", "nothing was cancelled",
				"claims orders cancel", errors.New("the person did not confirm the cancel; nothing was cancelled"))
			if ask != nil || err != nil {
				return ask, mcpOrderSummary{}, err
			}
		}
		body.ResourceVersion = o.Metadata.ResourceVersion
		o, err = svc.client.CancelWith(in.ID, body)
		if err != nil {
			return nil, mcpOrderSummary{}, err
		}
		return nil, mcpOrderSummaryFrom(o), nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "teardown_order",
		Description: "Remove what a merged order built: the service opens a delete-claim pull request; once a person (or an approver) merges it, " +
			"the resource is deleted and its data is gone. Never auto-merges. Before an order is merged use cancel_order instead. " +
			"The reason is the person's: if they gave none, ask them for it first; never make one up or derive it from the order. " +
			"Before anything is sent the person is asked to confirm. Follow it with get_order (phases TeardownPROpen, TearingDown, Deleted).",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &yes},
	}, func(_ context.Context, req *mcp.CallToolRequest, in mcpOrderActionInput) (*mcp.CallToolResult, mcpOrderSummary, error) {
		svc, err := resolve()
		if err != nil {
			return nil, mcpOrderSummary{}, err
		}
		if strings.TrimSpace(in.Reason) == "" {
			return nil, mcpOrderSummary{}, errors.New("reason is required: ask the person why it is torn down and pass their words (shown in the pull request)")
		}
		o, err := mcpActionTarget(svc, in, "teardown")
		if err != nil {
			return nil, mcpOrderSummary{}, err
		}
		body := orders.TeardownRequest{Reason: strings.TrimSpace(in.Reason)}
		if !clientConfirms {
			text := mcpTeardownText(o, in.ID, body.Reason)
			ask, err := mcpAskConfirm(req, confirmOrderState("teardown", o, text, body), text, "a teardown", "nothing was torn down",
				"claims orders teardown", errors.New("the person did not confirm the teardown; nothing was torn down"))
			if ask != nil || err != nil {
				return ask, mcpOrderSummary{}, err
			}
		}
		body.ResourceVersion = o.Metadata.ResourceVersion
		o, err = svc.client.Teardown(in.ID, body)
		if err != nil {
			return nil, mcpOrderSummary{}, err
		}
		out := mcpOrderSummaryFrom(o)
		out.PullRequest = o.TeardownPRURL()
		return nil, out, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "dismiss_order",
		Description: "Close a Failed or Cancelled order of which nothing is left (files, branches, PRs, resources): it ends Dismissed and leaves the default lists. " +
			"The service checks that nothing is left and says what is. Before anything is sent the person is asked to confirm.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &no, IdempotentHint: true},
	}, func(_ context.Context, req *mcp.CallToolRequest, in mcpOrderActionInput) (*mcp.CallToolResult, mcpOrderSummary, error) {
		svc, err := resolve()
		if err != nil {
			return nil, mcpOrderSummary{}, err
		}
		o, err := mcpActionTarget(svc, in, "dismiss")
		if err != nil {
			return nil, mcpOrderSummary{}, err
		}
		body := orders.DismissRequest{Reason: strings.TrimSpace(in.Reason)}
		if !clientConfirms {
			text := mcpDismissText(o, in.ID)
			ask, err := mcpAskConfirm(req, confirmOrderState("dismiss", o, text, body), text, "a dismiss", "nothing was dismissed",
				"claims orders dismiss", errors.New("the person did not confirm the dismiss; nothing was dismissed"))
			if ask != nil || err != nil {
				return ask, mcpOrderSummary{}, err
			}
		}
		body.ResourceVersion = o.Metadata.ResourceVersion
		o, err = svc.client.Dismiss(in.ID, body)
		if err != nil {
			return nil, mcpOrderSummary{}, err
		}
		return nil, mcpOrderSummaryFrom(o), nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_messages",
		Description: "List the person's inbox of order messages (PR open, Ready, Failed, teardown, ...), newest first.",
		Annotations: ro,
	}, func(_ context.Context, _ *mcp.CallToolRequest, in mcpMessagesInput) (*mcp.CallToolResult, mcpMessageList, error) {
		svc, err := resolve()
		if err != nil {
			return nil, mcpMessageList{}, err
		}
		ms, err := svc.client.Messages(in.View, in.Unread)
		if err != nil {
			return nil, mcpMessageList{}, err
		}
		if ms == nil {
			ms = []orders.Message{}
		}
		return nil, mcpMessageList{Messages: ms}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "mark_message_read",
		Description: "Mark one inbox message read for the person.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &no, IdempotentHint: true},
	}, func(_ context.Context, _ *mcp.CallToolRequest, in mcpMessageInput) (*mcp.CallToolResult, orders.Message, error) {
		svc, err := resolve()
		if err != nil {
			return nil, orders.Message{}, err
		}
		m, err := svc.client.MarkRead(in.ID)
		if err != nil {
			return nil, orders.Message{}, err
		}
		return nil, *m, nil
	})

	return s
}

// mcpPrepareOrder checks an order against the person's catalog entry, the
// same checks as claims order --non-interactive and stricter: the template
// must be in the catalog, every required parameter given, the cluster one
// that takes it. It returns the request and the text the person confirms.
func mcpPrepareOrder(svc *orderService, in mcpOrderRequest) (orders.CreateRequest, string, error) {
	req := orders.CreateRequest{Template: in.Template, ManagementCluster: in.ManagementCluster, Reason: strings.TrimSpace(in.Reason)}
	if req.Template == "" {
		return req, "", fmt.Errorf("template is required (list_templates)")
	}
	if req.Reason == "" {
		return req, "", fmt.Errorf("reason is required: what the order is for, in the person's words (shown in the pull request)")
	}
	p := in.Parameters
	if p == nil {
		p = map[string]any{}
	}
	if err := refuseServiceParams(p); err != nil {
		return req, "", fmt.Errorf("%s", strings.ReplaceAll(err.Error(), "--cluster", "management_cluster of the order tool"))
	}
	ct, err := svc.catalog.Template(req.Template)
	if err != nil {
		return req, "", err
	}
	tmpl := &ct.Template
	if len(tmpl.Spec.Secrets) > 0 {
		return req, "", fmt.Errorf("template %s has secrets, which are encrypted on the person's machine: it cannot be ordered here (claims render --create-pr)", req.Template)
	}
	names := ct.ClusterNames()
	switch {
	case req.ManagementCluster == "" && len(names) == 1:
		req.ManagementCluster = names[0]
	case req.ManagementCluster == "":
		return req, "", fmt.Errorf("management_cluster is required: one of %s", strings.Join(names, ", "))
	case !slices.Contains(names, req.ManagementCluster):
		return req, "", fmt.Errorf("template %s cannot be ordered on %s by this person; it can on: %s", req.Template, req.ManagementCluster, strings.Join(names, ", "))
	}
	known := map[string]bool{}
	for _, prm := range tmpl.Spec.Parameters {
		known[prm.Name] = true
	}
	for k := range p {
		if !known[k] {
			return req, "", fmt.Errorf("template %s has no parameter %s (get_template)", req.Template, k)
		}
	}
	if missing := missingRequired(tmpl, withFixed(tmpl, p)); len(missing) > 0 {
		return req, "", fmt.Errorf("missing required parameters: %s (ask the person; get_template shows what is allowed)", strings.Join(missing, ", "))
	}
	req.Parameters = orders.WithoutServiceParams(dropInactiveAsServer(tmpl, p))
	return req, mcpOrderText(req), nil
}

// mcpPrepareChange checks a change against the order and its template
// (as claims orders change does) and returns the order, the request (without
// resourceVersion, see confirmOrderState) and the text the person confirms.
func mcpPrepareChange(svc *orderService, in mcpChangeRequest) (*orders.Order, orders.ChangeRequest, string, error) {
	req := orders.ChangeRequest{Reason: strings.TrimSpace(in.Reason)}
	if in.ID == "" {
		return nil, req, "", errors.New("id is required (list_orders)")
	}
	if req.Reason == "" {
		return nil, req, "", errors.New("reason is required: why the order changes, in the person's words (shown in the pull request)")
	}
	if len(in.Parameters) == 0 {
		return nil, req, "", errors.New("parameters: name at least one parameter to change (get_template shows the changeable ones)")
	}
	if err := refuseServiceParams(in.Parameters); err != nil {
		return nil, req, "", fmt.Errorf("%s", strings.ReplaceAll(err.Error(), "--cluster", "the order's management cluster"))
	}
	o, err := svc.client.Get(in.ID)
	if err != nil {
		return nil, req, "", err
	}
	if o.Phase() != "Ready" {
		return nil, req, "", fmt.Errorf("order %s is %s: only a Ready order can be changed", in.ID, o.Phase())
	}
	ct, err := svc.catalog.Template(o.Spec.Template)
	if err != nil {
		return nil, req, "", fmt.Errorf("reading template %s: %w", o.Spec.Template, err)
	}
	p := typedParams(&ct.Template, in.Parameters)
	if err := checkChangeable(&ct.Template, p); err != nil {
		return nil, req, "", err
	}
	cur := o.CurrentParameters()
	for k, v := range p {
		if c, ok := cur[k]; ok && valueText(c) == valueText(v) {
			return nil, req, "", fmt.Errorf("%s is %v already", k, v)
		}
	}
	req.Parameters = p
	restart := ""
	if in.Reboot != "" || in.RebootAt != "" {
		if !o.Resizable() {
			return nil, req, "", fmt.Errorf("reboot: only for a VM order (%s is not)", in.ID)
		}
		if req.Reboot, req.RebootAt, err = rebootRequest(in.Reboot, in.RebootAt); err != nil {
			return nil, req, "", err
		}
	}
	if o.Resizable() {
		when := map[string]string{"": "this evening, 19:00-22:00 Europe/Berlin", "evening": "this evening, 19:00-22:00 Europe/Berlin",
			"now": "right after the merge"}[req.Reboot]
		if req.RebootAt != nil {
			when = "from " + req.RebootAt.Format("2006-01-02 15:04 MST")
		}
		restart = "\nIf the size changes, the VM restarts and grows its filesystems " + when + "."
		if req.Reboot == "none" {
			restart = "\nThe service does not restart the VM: restart it and grow its filesystems yourself once the change is applied."
		}
	}
	text := fmt.Sprintf("Change order %s?\n%s\nReason: %s%s\n%s\n%s\nThis opens a change-claim pull request; the change is applied once someone merges it.",
		in.ID, changeSummary(cur, p), oneLine(req.Reason), restart, mcpOrderLine(o), mcpOrderDetails(o))
	return o, req, text, nil
}

// mcpActionTarget reads the order of a cancel, teardown or dismiss and
// refuses phases the service would refuse anyway, before anyone is asked.
// It is read again after the yes: confirmOrderState refuses an order that
// moved since it was shown, and the request carries the resourceVersion just
// read, so the service answers 409 if it moves after that.
func mcpActionTarget(svc *orderService, in mcpOrderActionInput, action string) (*orders.Order, error) {
	if in.ID == "" {
		return nil, errors.New("id is required (list_orders)")
	}
	if len(in.Reason) > 500 {
		return nil, errors.New("reason: at most 500 characters")
	}
	o, err := svc.client.Get(in.ID)
	if err != nil {
		return nil, err
	}
	phase := o.Phase()
	beforeMerge := phase == "" || phase == "Ordered" || phase == "Placed" || phase == "PROpen"
	switch action {
	case "cancel":
		if !beforeMerge {
			if phase == "Cancelled" {
				return nil, fmt.Errorf("order %s is Cancelled already", in.ID)
			}
			return nil, fmt.Errorf("order %s is %s: only an order before the merge (Ordered, Placed, PROpen) can be cancelled; a merged one is torn down (teardown_order)", in.ID, phase)
		}
	case "teardown":
		switch {
		case beforeMerge:
			return nil, fmt.Errorf("order %s is %s: it is not merged yet, cancel it instead (cancel_order)", in.ID, phase)
		case phase == "TeardownPROpen" || phase == "TearingDown":
			return nil, fmt.Errorf("order %s is %s: a teardown runs already (get_order)", in.ID, phase)
		case phase == "Deleted" || phase == "Cancelled" || phase == "Dismissed":
			return nil, fmt.Errorf("order %s is %s: nothing to tear down", in.ID, phase)
		}
	case "dismiss":
		if phase == "Dismissed" {
			return nil, fmt.Errorf("order %s is Dismissed already", in.ID)
		}
		if phase != "Failed" && phase != "Cancelled" {
			next := ""
			switch {
			case beforeMerge:
				next = "; cancel it first (cancel_order)"
			case phase == "TeardownPROpen" || phase == "TearingDown":
				next = "; a teardown runs already (get_order)"
			case phase != "Deleted":
				next = "; tear it down to remove what it built (teardown_order)"
			}
			return nil, fmt.Errorf("order %s is %s: only Failed or Cancelled orders can be dismissed%s", in.ID, phase, next)
		}
	}
	return o, nil
}

// Confirmation texts: clients fold a long message (Claude Code shows three
// lines and, in a narrow terminal, cuts each after about 40 characters). So
// the first three short lines say what happens to what, why and where, there
// are no blank lines, and details follow below (claims#182, claims#186).

// mcpTeardownText is what the person confirms for a teardown: what is
// deleted, then why, then the order.
func mcpTeardownText(o *orders.Order, id, reason string) string {
	what := o.XRName()
	if what == "" {
		what = "what it built"
	}
	return fmt.Sprintf("Delete %s and its data?\nReason: %s\n%s, %s, %s\n%s\nThis opens a delete-claim pull request; the deletion starts once it is merged.",
		what, oneLine(reason), id, o.Phase(), o.Spec.Placement.ManagementCluster, mcpOrderDetails(o))
}

// mcpCancelText is what the person confirms for a cancel.
func mcpCancelText(o *orders.Order, id string) string {
	return fmt.Sprintf("Cancel order %s?\n%s\nNothing is built, its PR is closed.\n%s\nThe order ends Cancelled.",
		id, mcpOrderLine(o), mcpOrderDetails(o))
}

// mcpDismissText is what the person confirms for a dismiss.
func mcpDismissText(o *orders.Order, id string) string {
	return fmt.Sprintf("Dismiss order %s?\n%s\nIt is hidden from the order lists.\n%s\nIt ends Dismissed; the service first checks that nothing of it is left.",
		id, mcpOrderLine(o), mcpOrderDetails(o))
}

// oneLine keeps a person's text from adding lines to a confirmation.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// mcpOrderLine names an order in one short line: name, phase, cluster.
func mcpOrderLine(o *orders.Order) string {
	line := string(o.Phase()) + ", " + o.Spec.Placement.ManagementCluster
	if n := o.Name(); n != "" {
		line = n + ", " + line
	}
	return line
}

// mcpOrderDetails is the rest: kind, template and pull request.
func mcpOrderDetails(o *orders.Order) string {
	line := "Template: " + o.Spec.Template
	if k := o.XRKind(); k != "" {
		line = "Kind: " + k + ", template: " + o.Spec.Template
	}
	if pr := o.PRURL(); pr != "" {
		line += "\nPull request: " + pr
	}
	return line
}

// mcpOrderText is what the person confirms.
func mcpOrderText(req orders.CreateRequest) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Order %s on %s?\nReason: %s\n", req.Template, req.ManagementCluster, oneLine(req.Reason))
	keys := make([]string, 0, len(req.Parameters))
	for k := range req.Parameters {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) > 0 {
		b.WriteString("Parameters:\n")
	}
	for _, k := range keys {
		fmt.Fprintf(&b, "  %s: %v\n", k, req.Parameters[k])
	}
	b.WriteString("This opens a pull request; it is built once someone merges it.")
	return b.String()
}

// errNotConfirmed is the answer when the person does not confirm.
var errNotConfirmed = errors.New("the person did not confirm the order; nothing was ordered")

// errChangeNotConfirmed: the person did not confirm a change.
var errChangeNotConfirmed = errors.New("the person did not confirm the change; nothing was changed")

// confirmKey signs the request state of a confirmation; per process, so a
// state is only good for this server.
var confirmKey = func() []byte {
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		panic(err)
	}
	return k
}()

// confirmState binds a confirmation to exactly the request it showed: kind
// (order, change:<id>, ...) and the body.
func confirmState(kind string, body any) string {
	raw, _ := json.Marshal(body) // maps marshal with sorted keys
	m := hmac.New(sha256.New, confirmKey)
	m.Write([]byte(kind + "\n"))
	m.Write(raw)
	return "confirm-" + kind + ":" + hex.EncodeToString(m.Sum(nil))
}

// confirmOrderState binds a confirmation to an order as the person saw it:
// the text (with phase, reason and values), the request and the order's
// generation. Not to its resourceVersion: the service writes the live status
// of a Ready order every few minutes, and each write changes it (claims#185).
// So body comes without it; set it after the yes.
func confirmOrderState(action string, o *orders.Order, text string, body any) string {
	return confirmState(action+":"+o.Metadata.Name, []any{o.Metadata.Generation, o.Phase(), text, body})
}

// mcpConfirmOrder asks the person through the client (a form elicitation
// without fields: accept or decline) in the multi round-trip style
// (SEP-2322): the first call returns the question (ask), the client asks the
// person and calls again with the answer; the SDK does the same round trip
// itself for clients on older protocol versions. The answer only counts for
// the request it was asked for (request state, HMAC). (nil, nil) = go on.
// A client without elicitation cannot ask, so the order is refused.
func mcpConfirmOrder(req *mcp.CallToolRequest, create orders.CreateRequest, text string) (*mcp.CallToolResult, error) {
	return mcpAskConfirm(req, confirmState("order", create), text, "an order", "nothing was ordered", "claims order", errNotConfirmed)
}

// mcpAskConfirm is mcpConfirmOrder for any request bound by state: what names
// the request ("an order"), nothing what did not happen, cli the command
// the person can use instead.
func mcpAskConfirm(req *mcp.CallToolRequest, state, text, what, nothing, cli string, declined error) (*mcp.CallToolResult, error) {
	if ip := req.Session.InitializeParams(); ip == nil || ip.Capabilities == nil || ip.Capabilities.Elicitation == nil {
		return nil, fmt.Errorf("this MCP client cannot ask the person to confirm %s (no elicitation support); %s. "+
			"The person can use %s, or restart the server with claims mcp --confirm=client to rely on the client's tool approval", what, nothing, cli)
	}
	answer, answered := req.Params.InputResponses["confirm"]
	if !answered {
		return &mcp.CallToolResult{
			InputRequests: mcp.InputRequestMap{"confirm": &mcp.ElicitParams{
				Message:         text,
				RequestedSchema: map[string]any{"type": "object", "properties": map[string]any{}},
			}},
			RequestState: state,
		}, nil
	}
	if !hmac.Equal([]byte(req.Params.RequestState), []byte(state)) {
		return nil, fmt.Errorf("the confirmation does not match this request (it was given for other values, or the order changed since); %s", nothing)
	}
	if r, ok := answer.(*mcp.ElicitResult); !ok || r.Action != "accept" {
		return nil, declined
	}
	return nil, nil
}

// Tool inputs.

type mcpNameInput struct {
	Name string `json:"name" jsonschema:"the template name, as list_templates shows it"`
}

type mcpListInput struct {
	AllVisible       bool   `json:"all_visible,omitempty" jsonschema:"list every order the person may see, not only their own"`
	Phase            string `json:"phase,omitempty" jsonschema:"only orders in this phase, e.g. PROpen, Ready, Failed"`
	Cluster          string `json:"cluster,omitempty" jsonschema:"only orders on this management cluster"`
	IncludeDismissed bool   `json:"include_dismissed,omitempty" jsonschema:"also list dismissed orders"`
}

type mcpOrderRequest struct {
	Template          string         `json:"template" jsonschema:"the template name (list_templates)"`
	ManagementCluster string         `json:"management_cluster,omitempty" jsonschema:"the management cluster (get_template lists those that take the template); may be left out when there is only one"`
	Parameters        map[string]any `json:"parameters,omitempty" jsonschema:"the template's parameters (get_template), name to value"`
	Reason            string         `json:"reason" jsonschema:"what the order is for, in the person's words; shown in the pull request"`
}

type mcpChangeRequest struct {
	ID         string         `json:"id" jsonschema:"the order ID (ord-...); the order must be Ready"`
	Parameters map[string]any `json:"parameters" jsonschema:"only the parameters to change, name to new value; only changeable ones (get_template)"`
	Reason     string         `json:"reason" jsonschema:"why the order changes, in the person's words; shown in the pull request"`
	Reboot     string         `json:"reboot,omitempty" jsonschema:"VM resize only: when the new size reaches the guest (restart, grow filesystems): evening (default, 19:00-22:00 Europe/Berlin), now (right after the merge), at (with reboot_at) or none (the person restarts the VM)"`
	RebootAt   string         `json:"reboot_at,omitempty" jsonschema:"with reboot at: start time, RFC 3339 with offset, at most 30 days ahead"`
}

// mcpCancelInput has no reason: the service takes none for a cancel, and a
// reason that goes nowhere would be lost silently (claims#183).
type mcpCancelInput struct {
	ID string `json:"id" jsonschema:"the order ID (ord-...)"`
}

type mcpOrderActionInput struct {
	ID     string `json:"id" jsonschema:"the order ID (ord-...)"`
	Reason string `json:"reason,omitempty" jsonschema:"why, in the person's words; required for teardown_order (shown in the pull request): ask the person if they gave none, never make one up; optional otherwise"`
}

type mcpMessagesInput struct {
	View   string `json:"view,omitempty" jsonschema:"mine (default), group or all (admins)"`
	Unread bool   `json:"unread,omitempty" jsonschema:"only messages not read yet"`
}

type mcpMessageInput struct {
	ID string `json:"id" jsonschema:"the message ID (list_messages)"`
}

type mcpMessageList struct {
	Messages []orders.Message `json:"messages"`
}

type mcpOrderInput struct {
	ID string `json:"id" jsonschema:"the order ID (ord-...)"`
}

// Tool outputs: small, stable views of the service's objects.

type mcpCluster struct {
	Name         string `json:"name"`
	Lab          string `json:"lab,omitempty"`
	Ready        bool   `json:"ready"`
	ReadyMessage string `json:"readyMessage,omitempty"`
}

func mcpClusters(cs []orders.CatalogCluster) []mcpCluster {
	out := make([]mcpCluster, 0, len(cs))
	for _, c := range cs {
		out = append(out, mcpCluster{Name: c.Name, Lab: c.Lab, Ready: c.Ready, ReadyMessage: c.ReadyMessage})
	}
	return out
}

type mcpTemplateSummary struct {
	Name        string       `json:"name"`
	Title       string       `json:"title,omitempty"`
	Description string       `json:"description,omitempty"`
	Tags        []string     `json:"tags,omitempty"`
	Clusters    []mcpCluster `json:"managementClusters"`
}

type mcpTemplateList struct {
	Templates []mcpTemplateSummary `json:"templates"`
}

type mcpParameter struct {
	Name        string   `json:"name"`
	Title       string   `json:"title,omitempty"`
	Description string   `json:"description,omitempty"`
	Type        string   `json:"type"`
	Required    bool     `json:"required,omitempty"`
	Default     any      `json:"default,omitempty"`
	Enum        []string `json:"enum,omitempty"`
	Multiselect bool     `json:"multiselect,omitempty"`
	Pattern     string   `json:"pattern,omitempty"`
	// ProfilePattern is the person's role profile's pattern; a value must
	// match it and pattern (claim-machinery-api#208).
	ProfilePattern string              `json:"profilePattern,omitempty"`
	ShowWhen       map[string][]string `json:"showWhen,omitempty"`
	// AllowedOwners are what an owner parameter may be set to (empty =
	// the orderer).
	AllowedOwners []string `json:"allowedOwners,omitempty"`
	// Changeable: change_order may change it after the order.
	Changeable bool `json:"changeable,omitempty"`
}

type mcpTemplate struct {
	Name        string         `json:"name"`
	Title       string         `json:"title,omitempty"`
	Description string         `json:"description,omitempty"`
	Clusters    []mcpCluster   `json:"managementClusters"`
	Parameters  []mcpParameter `json:"parameters"`
	// Fixed are values the person's role profile sets: shown, never asked.
	Fixed map[string]any `json:"fixed,omitempty"`
	// HasSecrets: such templates are ordered with claims render, not
	// through the order service.
	HasSecrets bool `json:"hasSecrets,omitempty"`
}

func mcpTemplateFrom(t *orders.CatalogTemplate) mcpTemplate {
	out := mcpTemplate{
		Name:        t.Template.Metadata.Name,
		Title:       t.Template.Metadata.Title,
		Description: t.Template.Metadata.Description,
		Clusters:    mcpClusters(t.Clusters),
		Parameters:  []mcpParameter{},
		HasSecrets:  len(t.Template.Spec.Secrets) > 0,
	}
	for _, p := range t.Template.Spec.Parameters {
		switch {
		case orders.IsServiceParam(p.Name):
			continue
		case p.Fixed:
			if out.Fixed == nil {
				out.Fixed = map[string]any{}
			}
			out.Fixed[p.Name] = p.Default
			continue
		case !isFormField(p):
			continue
		}
		out.Parameters = append(out.Parameters, mcpParameterFrom(p))
	}
	return out
}

func mcpParameterFrom(p templates.Parameter) mcpParameter {
	m := mcpParameter{
		Name: p.Name, Title: p.Title, Description: p.Description, Type: p.Type,
		Required: p.Required, Default: p.Default, Enum: p.Enum, Multiselect: p.Multiselect,
		Pattern: p.Pattern, ProfilePattern: p.ProfilePattern, ShowWhen: p.ShowWhen,
		Changeable: p.Changeable,
	}
	if p.Identity == "owner" {
		m.AllowedOwners = p.AllowedOwners
	}
	return m
}

type mcpClusterInfo struct {
	Name         string   `json:"name"`
	Lab          string   `json:"lab,omitempty"`
	Cordoned     bool     `json:"cordoned"`
	AllowedKinds []string `json:"allowedKinds,omitempty"`
}

type mcpClusterList struct {
	Clusters []mcpClusterInfo `json:"clusters"`
}

type mcpOrderSummary struct {
	ID                string    `json:"id"`
	Template          string    `json:"template"`
	Name              string    `json:"name,omitempty"`
	ManagementCluster string    `json:"managementCluster,omitempty"`
	Phase             string    `json:"phase"`
	RequestedBy       string    `json:"requestedBy,omitempty"`
	Created           time.Time `json:"created"`
	PullRequest       string    `json:"pullRequest,omitempty"`
}

// mcpChangeResult is change_order's answer: the order with the change's
// pull request (pullRequest stays the order's own).
type mcpChangeResult struct {
	mcpOrderSummary
	Attempt           int    `json:"attempt,omitempty" jsonschema:"the change attempt"`
	ChangePullRequest string `json:"changePullRequest,omitempty" jsonschema:"the change-claim pull request that carries this change; empty if the service has not opened it yet"`
}

// mcpChangeWait is how long change_order waits for the service to open the
// change pull request (a var for tests).
var mcpChangeWait, mcpChangePoll = 20 * time.Second, time.Second

// mcpChangeResultFrom waits until the service opened the change pull
// request of o's change attempt (or the change ended), then answers with
// it and the order's phase then (#122: the request's answer is the order
// before the controller saw the change).
func mcpChangeResultFrom(ctx context.Context, c *orders.Client, o *orders.Order) mcpChangeResult {
	attempt := 0
	if o.Spec.Change != nil {
		attempt = o.Spec.Change.Attempt
	}
	deadline := time.Now().Add(mcpChangeWait)
	for {
		if st := o.Status.Change; st != nil && st.Attempt == attempt && (o.ChangePRURL() != "" || st.Outcome != "") {
			break
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			break
		}
		time.Sleep(mcpChangePoll)
		next, err := c.Get(o.ID())
		if err != nil {
			break
		}
		o = next
	}
	r := mcpChangeResult{mcpOrderSummary: mcpOrderSummaryFrom(o), Attempt: attempt}
	if st := o.Status.Change; st != nil && st.Attempt == attempt {
		r.ChangePullRequest = o.ChangePRURL()
	}
	return r
}

type mcpOrderList struct {
	Orders []mcpOrderSummary `json:"orders"`
}

func mcpOrderSummaryFrom(o *orders.Order) mcpOrderSummary {
	return mcpOrderSummary{
		ID: o.ID(), Template: o.Spec.Template, Name: o.Name(),
		ManagementCluster: o.Spec.Placement.ManagementCluster,
		Phase:             o.Phase(), RequestedBy: o.Spec.RequestedBy,
		Created: o.Metadata.CreationTimestamp, PullRequest: o.PRURL(),
	}
}

type mcpHistoryEntry struct {
	Phase   string    `json:"phase"`
	Time    time.Time `json:"time"`
	Message string    `json:"message,omitempty"`
}

type mcpOrder struct {
	mcpOrderSummary
	Reason          string         `json:"reason,omitempty"`
	Message         string         `json:"message,omitempty"`
	Parameters      map[string]any `json:"parameters,omitempty"`
	XR              string         `json:"xr,omitempty"`
	Address         string         `json:"address,omitempty"`
	TeardownPR      string         `json:"teardownPullRequest,omitempty"`
	TeardownOutcome string         `json:"teardownOutcome,omitempty"`
	Usage           *orders.Usage  `json:"usage,omitempty"`
	// CurrentParameters are the values the order is built with now (after
	// its changes); Change is its latest change.
	CurrentParameters map[string]any    `json:"currentParameters,omitempty"`
	Change            *mcpChange        `json:"change,omitempty"`
	History           []mcpHistoryEntry `json:"history,omitempty"`
}

// mcpChange is an order's latest change.
type mcpChange struct {
	Attempt     int            `json:"attempt"`
	RequestedBy string         `json:"requestedBy,omitempty"`
	Reason      string         `json:"reason,omitempty"`
	Parameters  map[string]any `json:"parameters,omitempty"`
	PullRequest string         `json:"pullRequest,omitempty"`
	Decision    string         `json:"decision,omitempty"`
	// Outcome: "" while it runs, Changed, Withdrawn or Failed.
	Outcome string `json:"outcome,omitempty"`
}

func mcpOrderFrom(o *orders.Order) mcpOrder {
	out := mcpOrder{
		mcpOrderSummary: mcpOrderSummaryFrom(o),
		Reason:          o.Spec.Reason, Message: o.Status.Message,
		Address: o.Address(), TeardownPR: o.TeardownPRURL(), TeardownOutcome: o.TeardownOutcome(),
		Usage: o.UsageText(),
	}
	if len(o.Spec.Parameters) > 0 {
		_ = json.Unmarshal(o.Spec.Parameters, &out.Parameters)
	}
	if k, n := o.XRKind(), o.XRName(); n != "" {
		out.XR = strings.TrimPrefix(fmt.Sprintf("%s/%s", k, n), "/")
	}
	if cur := o.CurrentParameters(); len(cur) > 0 {
		out.CurrentParameters = orders.WithoutServiceParams(cur)
	}
	if c := o.Spec.Change; c != nil {
		mc := &mcpChange{Attempt: c.Attempt, RequestedBy: c.RequestedBy, Reason: c.Reason, PullRequest: o.ChangePRURL(), Outcome: o.ChangeOutcome()}
		_ = json.Unmarshal(c.Parameters, &mc.Parameters)
		if d := c.Decision; d != nil {
			mc.Decision = d.Decision + " by " + d.By
		}
		out.Change = mc
	}
	for _, h := range o.Status.History {
		out.History = append(out.History, mcpHistoryEntry{Phase: h.Phase, Time: h.Time, Message: h.Message})
	}
	return out
}
