package cmd

import (
	"context"
	"encoding/json"
	"fmt"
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
// This first stage only reads. Ordering (with a confirmation the server asks
// for itself, MCP elicitation) and the inbox follow; cancel, teardown and
// dismiss after that.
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

Tools: list_templates, get_template, list_clusters, list_orders, get_order.
This version only reads; it never orders, cancels or tears anything down.`,
	Args: cobra.NoArgs,
	RunE: func(c *cobra.Command, _ []string) error {
		return runMCP(c.Context(), &mcp.StdioTransport{})
	},
}

func init() {
	addOrderServiceFlags(mcpCmd)
	rootCmd.AddCommand(mcpCmd)
}

func runMCP(ctx context.Context, t mcp.Transport) error {
	if ctx == nil {
		ctx = context.Background()
	}
	return newMCPServer(resolveOrderService).Run(ctx, t)
}

// newMCPServer registers the tools. resolve is called per tool call, so a
// claims login after the start takes effect without a restart.
func newMCPServer(resolve func() (*orderService, error)) *mcp.Server {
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
			"Parameters the service or the role profile sets are not listed.",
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

	return s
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
	Name        string              `json:"name"`
	Title       string              `json:"title,omitempty"`
	Description string              `json:"description,omitempty"`
	Type        string              `json:"type"`
	Required    bool                `json:"required,omitempty"`
	Default     any                 `json:"default,omitempty"`
	Enum        []string            `json:"enum,omitempty"`
	Multiselect bool                `json:"multiselect,omitempty"`
	Pattern     string              `json:"pattern,omitempty"`
	ShowWhen    map[string][]string `json:"showWhen,omitempty"`
	// AllowedOwners are what an owner parameter may be set to (empty =
	// the orderer).
	AllowedOwners []string `json:"allowedOwners,omitempty"`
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
		Pattern: p.Pattern, ShowWhen: p.ShowWhen,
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
	Reason          string            `json:"reason,omitempty"`
	Message         string            `json:"message,omitempty"`
	Parameters      map[string]any    `json:"parameters,omitempty"`
	XR              string            `json:"xr,omitempty"`
	Address         string            `json:"address,omitempty"`
	TeardownPR      string            `json:"teardownPullRequest,omitempty"`
	TeardownOutcome string            `json:"teardownOutcome,omitempty"`
	Usage           *orders.Usage     `json:"usage,omitempty"`
	History         []mcpHistoryEntry `json:"history,omitempty"`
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
	for _, h := range o.Status.History {
		out.History = append(out.History, mcpHistoryEntry{Phase: h.Phase, Time: h.Time, Message: h.Message})
	}
	return out
}
