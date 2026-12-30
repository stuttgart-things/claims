package cmd

// claims templates, claims clusters, claims order, claims orders: ordering
// through machinery-order-service without a git token
// (docs/adr/0002-order-through-the-order-service.md), each with an
// interactive and a programmatic face
// (docs/adr/0001-interactive-and-programmatic.md).

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"

	"github.com/stuttgart-things/claims/internal/orders"
	"github.com/stuttgart-things/claims/internal/params"
	"github.com/stuttgart-things/claims/internal/templates"
)

// EnvOrdersURL names the order service like --orders-url.
const EnvOrdersURL = "CLAIM_ORDERS_URL"

var (
	ordersURLFlag   string
	orderAPIURLFlag string
	outputFlag      string
	orderNonInter   bool

	orderCluster     string
	orderReason      string
	orderAutoMerge   bool
	orderParams      []string
	orderParamsFile  string
	orderWait        bool
	orderWaitTimeout time.Duration
	// timeoutSet: --timeout was given, so a wait for capacity counts too.
	timeoutSet        bool
	ordersMine        bool
	ordersPhase       string
	ordersClusterFilt string
	watchUntil        string
	watchInterval     time.Duration

	teardownReason    string
	teardownAutoMerge bool
	teardownWait      bool
	teardownTimeout   time.Duration
)

// interactiveMode is the ADR 0001 rule: interactive at a terminal unless
// --non-interactive or -o json says otherwise.
func interactiveMode() bool {
	return !orderNonInter && outputFlag != "json" && isTTY(os.Stdin)
}

func addOutputFlag(c *cobra.Command) {
	c.Flags().StringVarP(&outputFlag, "output", "o", "table", "Output format: table or json")
}

func checkOutput() error {
	if outputFlag != "table" && outputFlag != "json" {
		return usagef("--output must be table or json, not %q", outputFlag)
	}
	return nil
}

// addOrderServiceFlags registers how to reach and authenticate to the order
// service (and claim-machinery-api, for template definitions).
func addOrderServiceFlags(c *cobra.Command) {
	c.Flags().StringVar(&ordersURLFlag, "orders-url", "", "machinery-order-service URL (or $"+EnvOrdersURL+", or the endpoint's orders-url)")
	c.Flags().StringVarP(&orderAPIURLFlag, "api-url", "a", "", "claim-machinery-api URL, for the login and template definitions (default: $CLAIM_API_URL, --endpoint, the current endpoint)")
	addEndpointFlag(c)
	addAPIAuthFlags(c)
}

// orderService resolves the order service URL and its auth. The login is
// the one of the claim-machinery-api endpoint (same ZITADEL project), unless
// --api-token / client credentials are given.
type orderService struct {
	client *orders.Client
	// catalog reads the template catalog, with a shorter timeout: a
	// programmatic order goes on without it.
	catalog *orders.Client
	api     apiTarget // zero when no API endpoint is known
	apiErr  error
}

// catalogTimeout bounds one read of the order service's template catalog.
var catalogTimeout = 15 * time.Second

// orderServiceURL is --orders-url, $CLAIM_ORDERS_URL or the endpoint's
// orders-url, in that order; "" when none is set.
func orderServiceURL() (string, apiTarget, error) {
	target, targetErr := resolveAPITarget(orderAPIURLFlag, false)
	url := ordersURLFlag
	if url == "" {
		url = os.Getenv(EnvOrdersURL)
	}
	if url == "" && targetErr == nil {
		url = target.Endpoint.OrdersURL
	}
	return url, target, targetErr
}

func resolveOrderService() (*orderService, error) {
	url, target, targetErr := orderServiceURL()
	if url == "" {
		fix := "pass --orders-url <url>, set " + EnvOrdersURL + ", or add it to the endpoint: claims endpoint add <name> <api-url> --orders-url <url>"
		return nil, usagef("no machinery-order-service URL\n%s", fix)
	}
	explicit, err := resolveAPIAuth()
	if err != nil {
		return nil, err
	}
	auth := explicit
	if auth == nil && targetErr == nil {
		auth = loginAuthFor(splitAPIURLs(target.URL)[0])
	}
	if auth == nil {
		warnf("no login for the order service: run `claims login`, or pass --api-token / --api-oidc-*")
	}
	svc := &orderService{
		client:  orders.New(url, auth.HTTPClient(30*time.Second)),
		catalog: orders.New(url, auth.HTTPClient(catalogTimeout)),
		api:     target, apiErr: targetErr,
	}
	return svc, nil
}

// claims templates

var templatesCmd = &cobra.Command{
	Use:     "templates [name]",
	GroupID: groupClaims,
	Short:   "List the templates you can order, or show one template's parameters",
	Long: `Lists the templates you can order, from the catalog of
machinery-order-service: only what your role may order and some management
cluster takes, with those clusters. With a name it shows the template's
parameters as your role profile narrows them (required, default, allowed
values, fixed values, when they apply). Needs only the login, no repository.

Without an order service URL (--orders-url, $CLAIM_ORDERS_URL or the
endpoint's orders-url) the list comes from claim-machinery-api directly and
is not filtered by management cluster.`,
	Example: `  claims templates
  claims templates native-vm-labul-proxmox
  claims templates -o json`,
	Args: cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		exitOn(runTemplates(os.Stdout, args))
	},
}

func runTemplates(out io.Writer, args []string) error {
	if err := checkOutput(); err != nil {
		return err
	}
	if url, _, _ := orderServiceURL(); url != "" {
		err := runCatalogTemplates(out, args)
		if !noCatalog(err) {
			return err
		}
		warnf("the order service has no template catalog (machinery-order-service before v0.20.0, or not configured)")
	}
	warnf("no order service URL: templates of claim-machinery-api, not filtered by management cluster (set --orders-url, $" + EnvOrdersURL + " or the endpoint's orders-url)")
	target, err := resolveAPITarget(orderAPIURLFlag, false)
	if err != nil {
		return err
	}
	auth, err := resolveAPIAuth()
	if err != nil {
		return err
	}
	client := newAPIClient(splitAPIURLs(target.URL)[0], auth)
	if len(args) == 1 {
		// The detail, not the list: with a token it carries the owner
		// values the caller may use (claim-machinery-api#147).
		t, err := client.FetchTemplate(args[0])
		var apiErr *templates.APIError
		if errors.As(err, &apiErr) && apiErr.Status == 404 {
			return &templates.APIError{Status: 404, Message: fmt.Sprintf("no template %q (list them: claims templates)", args[0])}
		}
		if err != nil {
			return err
		}
		return printTemplate(out, t, nil)
	}
	list, err := client.FetchTemplates()
	if err != nil {
		return err
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Metadata.Name < list[j].Metadata.Name })
	if outputFlag == "json" {
		return writeJSON(out, list)
	}
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tTYPE\tTITLE")
	for _, t := range list {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", t.Metadata.Name, t.Spec.Type, firstNonEmpty(t.Metadata.Title, t.Metadata.Description))
	}
	_ = tw.Flush()
	_, _ = fmt.Fprintln(out, "\nParameters of one: claims templates <name>; order: claims order <name>")
	return nil
}

// noCatalog: the order service answered that it has no catalog (501), or
// the list route is missing (404 from an older service).
func noCatalog(err error) bool {
	var apiErr *templates.APIError
	return errors.As(err, &apiErr) && (apiErr.Status == 501 || errors.Is(err, errNoCatalogRoute))
}

// errNoCatalogRoute marks a 404 of the catalog list: the route itself is
// missing (a template list never 404s).
var errNoCatalogRoute = errors.New("no catalog route")

// runCatalogTemplates is claims templates from the order service's catalog.
func runCatalogTemplates(out io.Writer, args []string) error {
	svc, err := resolveOrderService()
	if err != nil {
		return err
	}
	if len(args) == 1 {
		ct, err := svc.client.Template(args[0])
		var apiErr *templates.APIError
		if errors.As(err, &apiErr) && apiErr.Status == 404 {
			return &templates.APIError{Status: 404, Message: cannotOrder(args[0], apiErr.Message)}
		}
		if err != nil {
			return err
		}
		if outputFlag == "json" {
			return writeRaw(out, ct.Raw)
		}
		return printTemplate(out, &ct.Template, ct.Clusters)
	}
	list, err := svc.client.Templates()
	var apiErr *templates.APIError
	if errors.As(err, &apiErr) && apiErr.Status == 404 {
		return fmt.Errorf("%w: %w", errNoCatalogRoute, err)
	}
	if err != nil {
		return err
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Template.Metadata.Name < list[j].Template.Metadata.Name })
	if outputFlag == "json" {
		items := make([]json.RawMessage, 0, len(list))
		for _, ct := range list {
			items = append(items, ct.Raw)
		}
		return writeJSON(out, items)
	}
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tTYPE\tCLUSTERS\tTITLE")
	for _, ct := range list {
		t := ct.Template
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", t.Metadata.Name, t.Spec.Type, strings.Join(ct.ClusterNames(), ","), firstNonEmpty(t.Metadata.Title, t.Metadata.Description))
	}
	_ = tw.Flush()
	_, _ = fmt.Fprintln(out, "\nParameters of one: claims templates <name>; order: claims order <name>")
	return nil
}

// printTemplate shows t's parameters; clusters, when known, are the
// management clusters it can be ordered on.
func printTemplate(out io.Writer, t *templates.ClaimTemplate, clusters []orders.CatalogCluster) error {
	if outputFlag == "json" {
		return writeJSON(out, t)
	}
	_, _ = fmt.Fprintf(out, "%s  (%s)\n", t.Metadata.Name, t.Spec.Type)
	if d := firstNonEmpty(t.Metadata.Description, t.Metadata.Title); d != "" {
		_, _ = fmt.Fprintf(out, "%s\n", d)
	}
	if len(clusters) > 0 {
		names := make([]string, 0, len(clusters))
		for _, c := range clusters {
			names = append(names, c.Name)
		}
		_, _ = fmt.Fprintf(out, "Management clusters: %s\n", strings.Join(names, ", "))
	}
	_, _ = fmt.Fprintln(out)
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "PARAMETER\tREQUIRED\tDEFAULT\tALLOWED\tWHEN")
	for _, p := range t.Spec.Parameters {
		if p.Fixed {
			// set by the caller's role profile: shown, never asked
			_, _ = fmt.Fprintf(tw, "%s\t\t%v\tfixed: %v\t%s\n", p.Name, p.Default, p.Default, showWhenText(p.ShowWhen))
			continue
		}
		if p.Hidden {
			continue
		}
		req := ""
		if p.Required {
			req = "yes"
		}
		def := ""
		if p.Default != nil {
			def = fmt.Sprint(p.Default)
		}
		allowed := strings.Join(p.Enum, ", ")
		if allowed == "" && p.Pattern != "" {
			allowed = "pattern " + patterns(p)
		}
		if p.Identity == "owner" && (len(p.AllowedOwners) > 0 || p.AnyOwner) {
			allowed = strings.Join(p.AllowedOwners, ", ")
			if p.AnyOwner {
				allowed += " (admin: any)"
			}
			if def == "" {
				def = "(your login)"
			}
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", p.Name, req, def, allowed, showWhenText(p.ShowWhen))
	}
	_ = tw.Flush()
	if cs := changeableParams(t); len(cs) > 0 {
		names := make([]string, 0, len(cs))
		for _, c := range cs {
			names = append(names, c.Name)
		}
		_, _ = fmt.Fprintf(out, "\nChangeable after the order: %s (claims orders change <id> -p name=value)\n", strings.Join(names, ", "))
	}
	_, _ = fmt.Fprintf(out, "\nOrder it: claims order %s --cluster <name> -p key=value ... (clusters: claims clusters)\n", t.Metadata.Name)
	return nil
}

func showWhenText(w map[string][]string) string {
	keys := make([]string, 0, len(w))
	for k := range w {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+strings.Join(w[k], "|"))
	}
	return strings.Join(parts, " ")
}

// claims clusters

var clustersCmd = &cobra.Command{
	Use:     "clusters",
	GroupID: groupClaims,
	Short:   "List the management clusters orders can go to",
	Long: `Lists the management clusters orders can go to: whether they take
orders, which XR kinds (KINDS, all = every kind), who may order with
--auto-merge, and who may name which clusters in an order's cluster
parameters such as clusters of minio-bucket (TARGET CLUSTERS; admins only
without rules). The rules follow the table. -o json is the service's answer.`,
	Example: `  claims clusters
  claims clusters -o json`,
	Args: cobra.NoArgs,
	Run: func(cmd *cobra.Command, args []string) {
		exitOn(runClusters(os.Stdout))
	},
}

func runClusters(out io.Writer) error {
	if err := checkOutput(); err != nil {
		return err
	}
	svc, err := resolveOrderService()
	if err != nil {
		return err
	}
	cs, err := svc.client.Clusters()
	if err != nil {
		return err
	}
	if outputFlag == "json" {
		// As the service sent them: fields claims does not know yet
		// (targetClusters before #167, allowedKinds before #141) pass.
		raws := make([]json.RawMessage, len(cs))
		for i, c := range cs {
			raws[i] = c.Raw
		}
		return writeJSON(out, raws)
	}
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tLAB\tTAKES ORDERS\tKINDS\tAUTO-MERGE\tTARGET CLUSTERS\tLIFETIME\tORDERS PATH")
	var rules, targets []string
	for _, c := range cs {
		takes := "yes"
		if c.Cordoned {
			takes = "no (cordoned)"
		}
		kinds := "all"
		if len(c.AllowedKinds) > 0 {
			kinds = strings.Join(c.AllowedKinds, ",")
		}
		am := "-"
		if c.AutoMerge != nil && len(c.AutoMerge.Rules) > 0 {
			am = fmt.Sprintf("%d rule(s)", len(c.AutoMerge.Rules))
			for _, r := range c.AutoMerge.Rules {
				rules = append(rules, "  "+c.Name+"  "+r.String())
			}
		}
		tc := "admins only"
		if c.TargetClusters != nil && len(c.TargetClusters.Rules) > 0 {
			tc = fmt.Sprintf("%d rule(s)", len(c.TargetClusters.Rules))
			for _, r := range c.TargetClusters.Rules {
				targets = append(targets, "  "+c.Name+"  "+r.String())
			}
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", c.Name, c.Lab, takes, kinds, am, tc, policyText(c.Lifetime), c.OrdersPath)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if len(rules) > 0 {
		_, _ = fmt.Fprintln(out, "\nAuto-merge rules (claims order --auto-merge):")
		for _, r := range rules {
			_, _ = fmt.Fprintln(out, r)
		}
	}
	if len(targets) > 0 {
		_, _ = fmt.Fprintln(out, "\nTarget cluster rules (who may name which clusters, e.g. -p clusters=a,b; admins always may):")
		for _, r := range targets {
			_, _ = fmt.Fprintln(out, r)
		}
	}
	return nil
}

// claims order

var orderCmd = &cobra.Command{
	Use:     "order [template]",
	GroupID: groupClaims,
	Short:   "Order a claim through machinery-order-service (no git token needed)",
	Long: `Orders a claim through machinery-order-service. The service renders it
with your login, opens the pull request with its own GitHub identity and
follows the order through merge and build; claims never touches git here.

At a terminal, claims asks for whatever is missing (template, cluster,
parameters) and confirms before ordering. Without a terminal, or with
--non-interactive / -o json, it never asks: template, --cluster and the
template's required parameters (-p / -f) must be given, and a missing one is
an error naming the flag.

The pull request waits for a human to merge it. --auto-merge asks the
service to merge it itself once its checks pass; the service allows that
only when a rule of the cluster covers you, the template and the parameters
(claims clusters shows the rules), and refuses the order otherwise.

--lifetime 7d asks for a lifetime: the service warns before it runs out,
'claims orders extend' moves it later (up to the cluster's max), and then
the service opens the teardown pull request, which a person always has to
merge or approve (never auto-merged). Without it the cluster's
default applies, if it has one (claims clusters, LIFETIME).

The result is the order ID and its phase. Follow it with
'claims orders watch <id>', or pass --wait.`,
	Example: `  claims order                                   # interactive
  claims order native-vm-labul-proxmox --cluster machinery-labul \
    -p name=demo -p size=small --reason "test VM"
  claims order native-vm-labul-proxmox --cluster machinery-labul -f params.yaml --wait -o json
  claims order native-vm-labul-proxmox --cluster machinery-labul \
    -p name=demo -p size=small --auto-merge --wait   # if a rule allows it`,
	Args: cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		timeoutSet = cmd.Flags().Changed("timeout")
		exitOn(runOrder(os.Stdout, args))
	},
}

func runOrder(out io.Writer, args []string) error {
	if err := checkOutput(); err != nil {
		return err
	}
	interactive := interactiveMode()
	svc, err := resolveOrderService()
	if err != nil {
		return err
	}
	req := orders.CreateRequest{ManagementCluster: orderCluster, Reason: orderReason, AutoMerge: orderAutoMerge, Lifetime: strings.TrimSpace(orderLifetime)}
	if len(args) == 1 {
		req.Template = args[0]
	}

	p := map[string]any{}
	if orderParamsFile != "" {
		pf, err := params.ParseFile(orderParamsFile)
		if err != nil {
			return usagef("--params-file: %v", err)
		}
		if len(pf.Templates) > 1 {
			return usagef("--params-file: claims order takes one template, the file has %d", len(pf.Templates))
		}
		if len(pf.Templates) == 1 {
			if req.Template == "" {
				req.Template = pf.Templates[0].Name
			}
			p = params.MergeParams(p, pf.Templates[0].Parameters)
		}
	}
	inline, err := params.ParseInlineParams(orderParams)
	if err != nil {
		return usagef("-p: %v", err)
	}
	p = params.MergeParams(p, inline)
	if err := refuseServiceParams(p); err != nil {
		return err
	}

	// The template from the order service's catalog: the caller's effective
	// schema (role profile applied) and the clusters that take it.
	// Interactive, it feeds the pickers and the form, and a failed read is
	// an error. Programmatic, a failed read of any kind (401, 403, 404, 5xx,
	// timeout) changes nothing: claims orders anyway and the service
	// decides, so exit code and stdout depend only on the POST and --wait
	// (scripts rely on that; the catalog can differ per identity).
	ct, err := catalogTemplate(svc, &req, interactive)
	if err != nil {
		return err
	}
	var tmpl *templates.ClaimTemplate
	if ct != nil {
		tmpl = &ct.Template
	}
	if req.Template == "" {
		return usagef("a template is required: claims order <template> (list them: claims templates)")
	}
	if tmpl != nil && len(tmpl.Spec.Secrets) > 0 {
		return fmt.Errorf("template %s has secrets, which are encrypted on your machine: order it with claims render --create-pr", tmpl.Metadata.Name)
	}

	if req.ManagementCluster == "" {
		if !interactive {
			return usagef("--cluster is required (list them: claims clusters)")
		}
		name, err := pickCluster(ct.Clusters)
		if err != nil {
			return err
		}
		req.ManagementCluster = name
	} else if interactive && !slices.Contains(ct.ClusterNames(), req.ManagementCluster) {
		return usagef("template %s cannot be ordered on %s for you; it can on: %s", req.Template, req.ManagementCluster, strings.Join(ct.ClusterNames(), ", "))
	}

	if tmpl != nil {
		warnFixed(tmpl, p)
		if interactive {
			form := newParamForm(tmpl, p)
			p, err = form.run(nil)
			if err != nil {
				return err
			}
			if req.Reason == "" {
				if err := huh.NewInput().Title("Reason (optional)").Description("Shown in the pull request").Value(&req.Reason).Run(); err != nil {
					return err
				}
			}
		} else {
			if missing := missingRequired(tmpl, withFixed(tmpl, p)); len(missing) > 0 {
				return usagef("missing required parameters: %s (pass -p name=value; see claims templates %s)", strings.Join(missing, ", "), tmpl.Metadata.Name)
			}
			if !slices.Contains(ct.ClusterNames(), req.ManagementCluster) {
				warnf(fmt.Sprintf("the catalog does not offer %s on %s for you (it does on: %s); ordering anyway, the service decides", req.Template, req.ManagementCluster, strings.Join(ct.ClusterNames(), ", ")))
			}
		}
		p = dropInactiveAsServer(tmpl, p)
	}
	// The form starts hidden parameters at their template defaults, the
	// service-set ones included (management_cluster, ...): never send them.
	req.Parameters = orders.WithoutServiceParams(p)

	if interactive {
		ok := true
		summary := fmt.Sprintf("%s on %s with %d parameter(s)", req.Template, req.ManagementCluster, len(p))
		if req.AutoMerge {
			summary += ", auto-merge"
		}
		if req.Lifetime != "" {
			summary += ", lifetime " + req.Lifetime
		}
		if err := huh.NewConfirm().Title("Order " + summary + "?").Affirmative("Order").Negative("Cancel").Value(&ok).Run(); err != nil {
			return err
		}
		if !ok {
			return errAborted
		}
	}

	o, err := svc.client.Create(req)
	if err != nil {
		return refusedOrder(req, err)
	}
	if orderWait {
		if outputFlag != "json" {
			printOrderLine(out, o)
		}
		o, err = watchOrder(out, svc.client, o.ID(), "", orderWaitTimeout, watchInterval, outputFlag != "json")
		if err != nil {
			return err
		}
	}
	if outputFlag == "json" {
		return writeRaw(out, o.Raw)
	}
	if !orderWait {
		printOrderLine(out, o)
		_, _ = fmt.Fprintf(out, "Follow it: claims orders watch %s\n", o.ID())
	}
	return nil
}

// missingRequired lists required, active parameters without a value or a
// default, in template order.
func missingRequired(t *templates.ClaimTemplate, p map[string]any) []string {
	active := dropInactive(io.Discard, t, withDefaults(t, p))
	var out []string
	for _, prm := range t.Spec.Parameters {
		if !prm.Required || prm.Hidden || prm.ValueFrom != nil {
			continue
		}
		if len(prm.ShowWhen) > 0 && !conditionsMet(prm.ShowWhen, active) {
			continue
		}
		if v, ok := p[prm.Name]; ok && fmt.Sprint(v) != "" {
			continue
		}
		if prm.Default != nil {
			continue
		}
		out = append(out, prm.Name)
	}
	return out
}

func withDefaults(t *templates.ClaimTemplate, p map[string]any) map[string]any {
	out := map[string]any{}
	for _, prm := range t.Spec.Parameters {
		if prm.Default != nil {
			out[prm.Name] = prm.Default
		}
	}
	for k, v := range p {
		out[k] = v
	}
	return out
}

func conditionsMet(when map[string][]string, values map[string]any) bool {
	for k, allowed := range when {
		v := fmt.Sprint(values[k])
		ok := false
		for _, a := range allowed {
			if a == v {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// catalogTemplate reads req.Template from the order service's catalog,
// picking it first when interactive and none is given. Programmatic it
// returns nil on any read error (see runOrder).
func catalogTemplate(svc *orderService, req *orders.CreateRequest, interactive bool) (*orders.CatalogTemplate, error) {
	if !interactive {
		if req.Template == "" {
			return nil, nil
		}
		ct, err := svc.catalog.Template(req.Template)
		if err != nil {
			return nil, nil
		}
		return ct, nil
	}
	if req.Template == "" {
		list, err := svc.catalog.Templates()
		if err != nil {
			return nil, err
		}
		if len(list) == 0 {
			return nil, errors.New("the order service offers you no template")
		}
		name, err := pickTemplate(list)
		if err != nil {
			return nil, err
		}
		req.Template = name
	}
	ct, err := svc.catalog.Template(req.Template)
	var apiErr *templates.APIError
	if errors.As(err, &apiErr) && apiErr.Status == 404 {
		return nil, &templates.APIError{Status: 404, Message: cannotOrder(req.Template, apiErr.Message)}
	}
	return ct, err
}

// withFixed is p as the service sees it: a field the caller's role profile
// fixes has its fixed value, whatever was given. Which fields are active
// (showWhen) and required follows from this, not from the given values.
func withFixed(t *templates.ClaimTemplate, p map[string]any) map[string]any {
	out := make(map[string]any, len(p))
	for k, v := range p {
		out[k] = v
	}
	for _, prm := range t.Spec.Parameters {
		if prm.Fixed && prm.Default != nil {
			out[prm.Name] = prm.Default
		}
	}
	return out
}

// dropInactiveAsServer drops from p the values of parameters that do not
// apply, judged on withFixed(p); the values kept are sent as given.
func dropInactiveAsServer(t *templates.ClaimTemplate, p map[string]any) map[string]any {
	keep := dropInactive(io.Discard, t, withFixed(t, p))
	out := make(map[string]any, len(p))
	for k, v := range p {
		if _, ok := keep[k]; ok {
			out[k] = v
		}
	}
	return out
}

// refuseServiceParams is the usage error for a parameter given with -p or
// -f that the order service sets itself (orders.ServiceParams).
func refuseServiceParams(p map[string]any) error {
	var set []string
	for _, name := range orders.ServiceParams {
		if _, ok := p[name]; ok {
			set = append(set, name)
		}
	}
	if len(set) == 0 {
		return nil
	}
	hint := ""
	if _, ok := p["management_cluster"]; ok {
		hint = "; choose the cluster with --cluster"
	}
	return usagef("parameter(s) %s are set by the order service, leave them out%s", strings.Join(set, ", "), hint)
}

// cannotOrder is the message for a template the catalog does not serve.
func cannotOrder(name, why string) string {
	msg := fmt.Sprintf("you cannot order template %q", name)
	// the service's reason starts with the name itself: say it once
	if why = strings.TrimPrefix(why, fmt.Sprintf("template %q: ", name)); why != "" {
		msg += ": " + why
	}
	return msg + " (list what you can: claims templates)"
}

// warnFixed warns (stderr) about every value given for a field the caller's
// role profile fixes: the server ignores and replaces it. The value is still
// sent; the server decides.
func warnFixed(t *templates.ClaimTemplate, p map[string]any) {
	for _, prm := range t.Spec.Parameters {
		if !prm.Fixed || prm.Default == nil {
			continue
		}
		if v, ok := p[prm.Name]; ok && fmt.Sprint(v) != fmt.Sprint(prm.Default) {
			warnf(fmt.Sprintf("%s is fixed by your profile to %v, your value is ignored", prm.Name, prm.Default))
		}
	}
}

// refusedOrder names the template in a 403 of the POST; the status, and
// so the exit code (3), stays.
func refusedOrder(req orders.CreateRequest, err error) error {
	var apiErr *templates.APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 403 {
		return err
	}
	named := *apiErr
	named.Message = fmt.Sprintf("order of template %s on %s refused: %s", req.Template, req.ManagementCluster, apiErr.Message)
	if strings.Contains(apiErr.Message, "missing role") {
		named.Message += " (list what you can order: claims templates)"
	}
	return &named
}

func pickTemplate(list []*orders.CatalogTemplate) (string, error) {
	opts := make([]huh.Option[string], 0, len(list))
	for _, ct := range list {
		t := ct.Template
		label := t.Metadata.Name
		if d := firstNonEmpty(t.Metadata.Title, t.Metadata.Description); d != "" {
			label += "  " + d
		}
		opts = append(opts, huh.NewOption(label, t.Metadata.Name))
	}
	var name string
	err := huh.NewSelect[string]().Title("Template").Options(opts...).Value(&name).Run()
	return name, err
}

// pickCluster offers the clusters the template can be ordered on; with
// only one it takes that one without asking.
func pickCluster(cs []orders.CatalogCluster) (string, error) {
	if len(cs) == 0 {
		return "", errors.New("no management cluster takes this template for you")
	}
	if len(cs) == 1 {
		warnf("ordering on " + cs[0].Name + ", the only management cluster that takes this template for you")
		return cs[0].Name, nil
	}
	opts := []huh.Option[string]{}
	for _, c := range cs {
		label := c.Name
		if c.Lab != "" {
			label += "  (" + c.Lab + ")"
		}
		if !c.Ready && c.ReadyMessage != "" {
			label += "  not ready: " + c.ReadyMessage
		}
		opts = append(opts, huh.NewOption(label, c.Name))
	}
	var name string
	err := huh.NewSelect[string]().Title("Management cluster").Options(opts...).Value(&name).Run()
	return name, err
}

// claims orders ...

var ordersCmd = &cobra.Command{
	Use:     "orders",
	GroupID: groupClaims,
	Short:   "Follow orders placed through machinery-order-service (list, get, watch, cancel, teardown, change, approve)",
	Long: `Follow orders: list the ones you may see (yours and your teams'),
show one, watch it until it is Ready (or fails), cancel it before the merge,
tear it down after the merge, change parameters of a Ready order (change),
extend its lifetime (extend).

Platform engineers approve or reject orders waiting in PROpen (pending,
approve, reject); the service merges or closes the pull request.

Phases: Ordered, WaitingForCapacity (no room yet, goes on by itself), PROpen
(pull request open, waits for an approval or a merge), Merged,
Applied, Building, Ready; or Cancelled, Failed (Dismissed once someone
closed it). A teardown goes on with
TeardownPROpen (delete-claim pull request open), TearingDown (merged, the
fleet repo deletes the object) and Deleted. A change goes ChangePROpen
(change-claim pull request open), Changing (merged, Flux applies it) and
Ready again.`,
	Example: `  claims orders list
  claims orders get ord-0123456789ab
  claims orders watch ord-0123456789ab
  claims orders cancel ord-0123456789ab
  claims orders pending
  claims orders approve ord-0123456789ab --comment "ok"
  claims orders reject ord-0123456789ab --reason "wrong size"
  claims orders teardown ord-0123456789ab --reason "test done" --auto-merge --wait
  claims orders change ord-0123456789ab -p size=large --reason "more memory"
  claims orders extend ord-0123456789ab --by 7d`,
}

var ordersListCmd = &cobra.Command{
	Use:     "list",
	Aliases: []string{"ls"},
	Short:   "List the orders you may see, newest first",
	Args:    cobra.NoArgs,
	Run: func(cmd *cobra.Command, args []string) {
		exitOn(runOrdersList(os.Stdout))
	},
}

func runOrdersList(out io.Writer) error {
	if err := checkOutput(); err != nil {
		return err
	}
	svc, err := resolveOrderService()
	if err != nil {
		return err
	}
	list, err := svc.client.List(orders.ListOptions{Mine: ordersMine, Phase: ordersPhase, Cluster: ordersClusterFilt})
	if err != nil {
		return err
	}
	return writeOrderList(out, list)
}

// writeOrderList prints list as the table of claims orders list, or with
// -o json as the service's objects.
func writeOrderList(out io.Writer, list []*orders.Order) error {
	if outputFlag == "json" {
		raws := make([]json.RawMessage, 0, len(list))
		for _, o := range list {
			raws = append(raws, o.Raw)
		}
		return writeJSON(out, raws)
	}
	if len(list) == 0 {
		_, _ = fmt.Fprintln(out, "No orders.")
		return nil
	}
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tTEMPLATE\tCLUSTER\tPHASE\tAGE\tEXPIRES\tREQUESTED BY\tPR")
	for _, o := range list {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", o.ID(), firstNonEmpty(o.Name(), o.XRName(), "-"), o.Spec.Template,
			o.Spec.Placement.ManagementCluster, o.Phase(), age(o.Metadata.CreationTimestamp), expiresShort(o), o.Spec.RequestedBy, listPR(o))
	}
	return tw.Flush()
}

// listPR is the pull request an order waits on: the teardown's or the
// change's while it is open, else the order's.
func listPR(o *orders.Order) string {
	switch o.Phase() {
	case "TeardownPROpen":
		if u := o.TeardownPRURL(); u != "" {
			return u
		}
	case "ChangePROpen", "Changing":
		if u := o.ChangePRURL(); u != "" {
			return u
		}
	}
	return o.PRURL()
}

var ordersGetCmd = &cobra.Command{
	Use:   "get <id>",
	Short: "Show one order: phase, pull request, address, timeline",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		exitOn(runOrdersGet(os.Stdout, args[0]))
	},
}

func runOrdersGet(out io.Writer, id string) error {
	if err := checkOutput(); err != nil {
		return err
	}
	svc, err := resolveOrderService()
	if err != nil {
		return err
	}
	o, err := svc.client.Get(id)
	if err != nil {
		return err
	}
	if outputFlag == "json" {
		return writeRaw(out, o.Raw)
	}
	printOrder(out, o)
	return nil
}

var ordersWatchCmd = &cobra.Command{
	Use:   "watch <id>",
	Short: "Print the order's phase changes until it is Ready, Failed, Cancelled, Dismissed or Deleted",
	Long: `Polls the order and prints each phase change. Ends at a final phase
(Ready, Failed, Cancelled, Dismissed, Deleted), at --until, or after
--timeout. Exit code 1 when it ends Failed, Cancelled or Dismissed, or times
out.

WaitingForCapacity goes on by itself once there is room. That wait does not
count for the default timeout; the service ends it (Cancelled) when it takes
too long. A --timeout you give counts all of it.

PROpen waits for someone to approve (claims orders approve) or merge the
pull request. While a teardown runs,
Ready is not final: the watch goes on until Deleted, and fails when the
teardown is withdrawn or cannot be delivered. The same while a change runs
(claims orders change), from the moment it is asked for: the watch goes on
until the order is Ready with the change, and fails when the change is
withdrawn or fails.`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		timeoutSet = cmd.Flags().Changed("timeout")
		exitOn(runOrdersWatch(os.Stdout, args[0]))
	},
}

func runOrdersWatch(out io.Writer, id string) error {
	if err := checkOutput(); err != nil {
		return err
	}
	svc, err := resolveOrderService()
	if err != nil {
		return err
	}
	o, err := watchOrder(out, svc.client, id, watchUntil, orderWaitTimeout, watchInterval, outputFlag != "json")
	if err != nil {
		return err
	}
	if outputFlag == "json" {
		return writeRaw(out, o.Raw)
	}
	return nil
}

// watchOrder polls id until a final phase (or until), printing each change
// when verbose.
func watchOrder(out io.Writer, c *orders.Client, id, until string, timeout, interval time.Duration, verbose bool) (*orders.Order, error) {
	deadline, polled := time.Now().Add(timeout), time.Now()
	last, lastMsg := "", ""
	sawTeardown, sawChange := false, false
	for {
		o, err := c.Get(id)
		if err != nil {
			return nil, err
		}
		// The time in the queue is not the order's own; it has its own end
		// (status.capacity.deadline).
		now := time.Now()
		if o.Phase() == orders.WaitingForCapacity && !timeoutSet {
			deadline = deadline.Add(now.Sub(polled))
		}
		polled = now
		// A line per phase change, and per new message within a phase (e.g.
		// what an auto-merge waits for), so a long PROpen says why.
		if ph := o.Phase(); ph != last || o.Status.Message != lastMsg {
			if verbose {
				line := fmt.Sprintf("%s  %-9s %s", time.Now().UTC().Format("15:04:05"), ph, o.Status.Message)
				if ph == "PROpen" && ph != last && o.PRURL() != "" {
					switch d := o.Spec.Decision; {
					case o.Spec.AutoMerge != nil:
						line += "  " + o.PRURL() + " (auto-merge once its checks pass)"
					case d != nil && d.Decision == "Approved":
						line += "  " + o.PRURL() + " (approved by " + d.By + ", merged once its checks pass)"
					default:
						line += "  " + o.PRURL() + " (waits for an approval or a merge: claims orders approve|reject " + o.ID() + ")"
					}
				}
				if ph == "TeardownPROpen" && ph != last && o.TeardownPRURL() != "" {
					if t := o.Spec.Teardown; t != nil && t.AutoMerge != nil {
						line += "  " + o.TeardownPRURL() + " (auto-merge once its checks pass)"
					} else {
						line += "  " + o.TeardownPRURL() + " (waits for a merge; merging deletes the object)"
					}
				}
				if ph == "ChangePROpen" && ph != last && o.ChangePRURL() != "" {
					line += "  " + o.ChangePRURL() + " (change pull request)"
				}
				if ph == "Ready" && o.Address() != "" {
					line += "  address " + o.Address()
				}
				// Right after claims orders change the order is still Ready.
				if ph == "Ready" && o.Changing() && !o.TearingDown() {
					line += fmt.Sprintf("  (change %d requested, its pull request follows)", o.Spec.Change.Attempt)
				}
				_, _ = fmt.Fprintln(out, strings.TrimRight(line, " "))
			}
			last, lastMsg = ph, o.Status.Message
		}
		if o.TearingDown() {
			sawTeardown = true
		}
		if o.Changing() {
			sawChange = true
		}
		switch outcome, change := o.TeardownOutcome(), o.ChangeOutcome(); {
		case until != "" && o.Phase() == until:
			return o, nil
		case o.Phase() == "Failed" || o.Phase() == "Cancelled" || o.Phase() == "Dismissed":
			return o, fmt.Errorf("order %s ended %s: %s", id, o.Phase(), o.Status.Message)
		case sawTeardown && (outcome == "Withdrawn" || outcome == "Failed"):
			return o, fmt.Errorf("teardown of order %s %s: %s", id, strings.ToLower(outcome), teardownWhy(o))
		// A teardown takes over from a change that was still running.
		case sawChange && !sawTeardown && (change == "Withdrawn" || change == "Failed"):
			return o, fmt.Errorf("change %d of order %s %s: %s", o.Spec.Change.Attempt, id, strings.ToLower(change), changeWhy(o))
		case orders.IsFinal(o.Phase()) && !o.TearingDown() && (o.Phase() != "Ready" || !o.Changing()):
			return o, nil
		case time.Now().After(deadline):
			return o, fmt.Errorf("order %s is still %s after %s (claims orders watch %s goes on)", id, o.Phase(), timeout, id)
		}
		time.Sleep(interval)
	}
}

var ordersCancelCmd = &cobra.Command{
	Use:   "cancel <id>",
	Short: "Withdraw an order before its pull request is merged",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		exitOn(runOrdersCancel(os.Stdout, args[0]))
	},
}

func runOrdersCancel(out io.Writer, id string) error {
	if err := checkOutput(); err != nil {
		return err
	}
	svc, err := resolveOrderService()
	if err != nil {
		return err
	}
	if interactiveMode() {
		ok := false
		if err := huh.NewConfirm().Title("Cancel order " + id + "?").Affirmative("Cancel it").Negative("Keep it").Value(&ok).Run(); err != nil {
			return err
		}
		if !ok {
			return errAborted
		}
	}
	o, err := svc.client.Cancel(id)
	if err != nil {
		return err
	}
	if outputFlag == "json" {
		return writeRaw(out, o.Raw)
	}
	_, _ = fmt.Fprintf(out, "Cancel requested for %s; the pull request is closed and the order ends Cancelled.\n", id)
	return nil
}

var ordersTeardownCmd = &cobra.Command{
	Use:   "teardown <id>",
	Short: "Remove what a merged order built, through a delete-claim pull request",
	Long: `Asks machinery-order-service to tear the order down. The service opens a
delete-claim/<name> pull request that removes the order's file; once it is
merged, the fleet repo's delete-claim-xr.yaml deletes the object on the
management cluster. The order goes TeardownPROpen, TearingDown, Deleted.

Whoever may see the order may tear it down. An approver decides it (claims
orders pending/approve/reject, Backstage /approvals) where a rule of the
cluster covers teardowns, else a human merges. --auto-merge lets
the service merge it once its checks pass, only for the orderer and only
where a rule of the cluster allows teardowns (claims clusters: "for
teardown"). --wait follows the order until Deleted.`,
	Example: `  claims orders teardown ord-0123456789ab --reason "test done"
  claims orders teardown ord-0123456789ab --auto-merge --wait`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		exitOn(runOrdersTeardown(os.Stdout, args[0]))
	},
}

func runOrdersTeardown(out io.Writer, id string) error {
	if err := checkOutput(); err != nil {
		return err
	}
	svc, err := resolveOrderService()
	if err != nil {
		return err
	}
	if interactiveMode() {
		ok := false
		if err := huh.NewConfirm().Title("Tear down order " + id + "?").
			Description("A delete-claim pull request removes its file; merging it deletes the object.").
			Affirmative("Tear it down").Negative("Keep it").Value(&ok).Run(); err != nil {
			return err
		}
		if !ok {
			return errAborted
		}
	}
	o, err := svc.client.Teardown(id, orders.TeardownRequest{Reason: teardownReason, AutoMerge: teardownAutoMerge})
	if err != nil {
		return err
	}
	verbose := outputFlag != "json"
	if verbose {
		how := "an approver decides it (claims orders approve/reject) or a human merges it"
		if t := o.Spec.Teardown; t != nil && t.AutoMerge != nil {
			how = "the service merges it once its checks pass (rule " + t.AutoMerge.Rule + ")"
		}
		_, _ = fmt.Fprintf(out, "Teardown requested for %s: a delete-claim pull request follows, %s.\n", id, how)
	}
	if teardownWait {
		o, err = watchOrder(out, svc.client, id, "", teardownTimeout, watchInterval, verbose)
		if err != nil {
			return err
		}
	}
	if !verbose {
		return writeRaw(out, o.Raw)
	}
	if !teardownWait {
		_, _ = fmt.Fprintf(out, "Follow it: claims orders watch %s\n", id)
	}
	return nil
}

// teardownWhy is the condition Teardown's message, else status.message.
func teardownWhy(o *orders.Order) string {
	for _, c := range o.Status.Conditions {
		if c.Type == "Teardown" && c.Message != "" {
			return c.Message
		}
	}
	return o.Status.Message
}

// addressRow says whether the address can be used yet: a VM has its address
// before it is Ready, and ssh is refused until its setup is done.
func addressRow(o *orders.Order) string {
	a := o.Address()
	switch {
	case a == "":
		return ""
	case o.Phase() == "Ready":
		return a
	case o.Phase() == "Deleted":
		return a + " (gone; last seen)"
	case o.Phase() == "TeardownPROpen" || o.Phase() == "TearingDown":
		return a + " (being torn down)"
	}
	return a + " (not ready yet: phase " + o.Phase() + "; ssh may be refused until Ready)"
}

// liveRow is the live object as machinery sees it, "" when the service has
// not looked yet.
func liveRow(o *orders.Order) string {
	l := o.Status.Live
	if l == nil {
		return ""
	}
	s := "not ready"
	switch {
	case !l.Found:
		s = "not found"
	case l.Ready:
		s = "ready"
	}
	if l.StatusMessage != "" {
		s += " – " + l.StatusMessage
	}
	return s
}

// capacityRow is the Capacity row of claims orders get: what the order takes
// from its pool and, while it waits, its place and until when it waits. What
// is missing is in the message already.
func capacityRow(o *orders.Order) string {
	c := o.Status.Capacity
	if c == nil {
		return ""
	}
	s := "pool " + c.Pool
	if len(c.Demand) > 0 {
		names := slices.Sorted(maps.Keys(c.Demand))
		for i, n := range names {
			names[i] = n + " " + c.Demand[n]
		}
		s += ", takes " + strings.Join(names, ", ")
	}
	if o.Phase() != orders.WaitingForCapacity {
		return s
	}
	if c.Position > 0 {
		s += fmt.Sprintf("; position %d", c.Position)
	}
	if c.Deadline != nil {
		s += "; waits until " + c.Deadline.UTC().Format(time.RFC3339) + " (" + inText(*c.Deadline) + "), then it is cancelled"
	}
	return s
}

// output helpers

func printOrderLine(out io.Writer, o *orders.Order) {
	_, _ = fmt.Fprintf(out, "Order %s: %s on %s, phase %s", o.ID(), o.Spec.Template, o.Spec.Placement.ManagementCluster, o.Phase())
	if o.Status.Message != "" {
		_, _ = fmt.Fprintf(out, " (%s)", o.Status.Message)
	}
	_, _ = fmt.Fprintln(out)
	if am := o.Spec.AutoMerge; am != nil {
		_, _ = fmt.Fprintf(out, "Auto-merge: the service merges the pull request once its checks pass (rule %s)\n", am.Rule)
	}
	if e := expiresText(o); o.ExpiresAt() == nil && e != "" {
		_, _ = fmt.Fprintf(out, "Expires: %s\n", e)
	} else if e != "" {
		_, _ = fmt.Fprintf(out, "Expires: %s; extend it with claims orders extend %s\n", e, o.ID())
	}
}

func printOrder(out io.Writer, o *orders.Order) {
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	row := func(k, v string) {
		if v != "" {
			_, _ = fmt.Fprintf(tw, "%s:\t%s\n", k, v)
		}
	}
	row("Order", o.ID())
	row("Template", o.Spec.Template)
	row("Cluster", o.Spec.Placement.ManagementCluster)
	row("Phase", o.Phase())
	row("Message", o.Status.Message)
	row("Requested by", o.Spec.RequestedBy)
	row("Reason", o.Spec.Reason)
	if am := o.Spec.AutoMerge; am != nil {
		row("Auto-merge", "yes, rule "+am.Rule)
	}
	row("Capacity", capacityRow(o))
	row("Lifetime", lifetimeRow(o))
	row("Expires", expiresText(o))
	row("Pull request", o.PRURL())
	row("Merged", shortSHA(o.MergeSHA()))
	if f := o.Status.Flux; f != nil {
		row("Flux", f.LastAppliedRevision)
	}
	if r := o.Status.XRRef; r != nil && r.Name != "" {
		xr := r.Kind + "/" + r.Name
		if r.Namespace != "" {
			xr += " (namespace " + r.Namespace + ")"
		}
		row("XR", xr)
	}
	row("Live", liveRow(o))
	if t := o.Spec.Teardown; t != nil {
		td := "requested by " + firstNonEmpty(t.RequestedBy, "n/a")
		if t.AutoMerge != nil {
			td += ", auto-merge rule " + t.AutoMerge.Rule
		}
		if outcome := o.TeardownOutcome(); outcome != "" {
			td += ", " + strings.ToLower(outcome)
		}
		row("Teardown", td)
		row("Teardown reason", t.Reason)
		row("Teardown PR", o.TeardownPRURL())
	}
	if c := o.Spec.Change; c != nil {
		row("Change", changeRow(o))
		row("Change reason", c.Reason)
		row("Change PR", o.ChangePRURL())
		row("Resize run", runRow(o))
	}
	row("Address", addressRow(o))
	row("Created", o.Metadata.CreationTimestamp.UTC().Format(time.RFC3339))
	_ = tw.Flush()
	if len(o.Status.History) > 0 {
		_, _ = fmt.Fprintln(out, "Timeline:")
		for _, h := range o.Status.History {
			_, _ = fmt.Fprintf(out, "  %s  %-9s %s\n", h.Time.UTC().Format("2006-01-02 15:04:05"), h.Phase, h.Message)
		}
	}
	if len(o.Status.Conditions) > 0 {
		_, _ = fmt.Fprintln(out, "Conditions:")
		for _, c := range o.Status.Conditions {
			line := fmt.Sprintf("  %s=%s", c.Type, c.Status)
			if c.Reason != "" {
				line += " " + c.Reason
			}
			if c.Message != "" {
				line += ": " + c.Message
			}
			_, _ = fmt.Fprintln(out, line)
		}
	}
	printUsage(out, o)
}

// printUsage prints "How to use" of a Ready order with a usage text
// (claims#157): each part under its title, platform parts marked; nothing
// without one. The text is Markdown and is printed as it is, indented.
func printUsage(out io.Writer, o *orders.Order) {
	u := o.UsageText()
	if u == nil {
		return
	}
	_, _ = fmt.Fprintln(out, "How to use:")
	indent := func(text string) {
		for _, l := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
			if strings.TrimSpace(l) == "" {
				_, _ = fmt.Fprintln(out)
				continue
			}
			_, _ = fmt.Fprintf(out, "  %s\n", l)
		}
	}
	if len(u.Parts) == 0 {
		indent(u.Text)
	}
	for i, p := range u.Parts {
		if strings.TrimSpace(p.Text) == "" {
			continue
		}
		if i > 0 {
			_, _ = fmt.Fprintln(out)
		}
		title := p.Title
		if p.Audience == "platform" {
			title = strings.TrimSpace(title + " (platform team)")
		}
		if title != "" {
			_, _ = fmt.Fprintf(out, "  %s\n", title)
		}
		indent(p.Text)
	}
	if u.Error != "" {
		_, _ = fmt.Fprintf(out, "  (part of the text could not be rendered: %s)\n", u.Error)
	}
}

func age(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

func writeJSON(out io.Writer, v any) error {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func writeRaw(out io.Writer, raw json.RawMessage) error {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return err
	}
	return writeJSON(out, v)
}

func init() {
	addOrderServiceFlags(templatesCmd)
	addOutputFlag(templatesCmd)
	for _, c := range []*cobra.Command{clustersCmd, orderCmd, ordersListCmd, ordersGetCmd, ordersWatchCmd, ordersCancelCmd, ordersTeardownCmd} {
		addOrderServiceFlags(c)
		addOutputFlag(c)
		c.Flags().BoolVar(&orderNonInter, "non-interactive", false, "Never ask (default without a terminal)")
	}
	f := orderCmd.Flags()
	f.StringVar(&orderCluster, "cluster", "", "Management cluster (list them: claims clusters)")
	f.StringVar(&orderReason, "reason", "", "Why, shown in the pull request")
	f.BoolVar(&orderAutoMerge, "auto-merge", false, "Let the service merge the pull request once its checks pass (only where a rule of the cluster allows it; see claims clusters)")
	f.StringArrayVarP(&orderParams, "param", "p", nil, "Parameter key=value (repeatable; commas stay in the value: -p clusters=a,b)")
	f.StringVarP(&orderParamsFile, "params-file", "f", "", "YAML/JSON file with template and parameters")
	f.BoolVar(&orderWait, "wait", false, "Wait until the order is Ready (or fails); PROpen waits for a merge")
	f.DurationVar(&orderWaitTimeout, "timeout", 60*time.Minute, "How long --wait waits")

	lf := ordersListCmd.Flags()
	lf.BoolVar(&ordersMine, "mine", false, "Only the orders you placed (not your teams')")
	lf.StringVar(&ordersPhase, "phase", "", "Only orders in this phase")
	lf.StringVar(&ordersClusterFilt, "cluster", "", "Only orders on this management cluster")

	wf := ordersWatchCmd.Flags()
	wf.StringVar(&watchUntil, "until", "", "Stop at this phase, e.g. PROpen")
	wf.DurationVar(&orderWaitTimeout, "timeout", 60*time.Minute, "Give up after this long")
	wf.DurationVar(&watchInterval, "interval", 10*time.Second, "Poll interval")

	tf := ordersTeardownCmd.Flags()
	tf.StringVar(&teardownReason, "reason", "", "Why, shown in the pull request")
	tf.BoolVar(&teardownAutoMerge, "auto-merge", false, "Let the service merge the teardown pull request once its checks pass (orderer only, where a rule allows teardowns)")
	tf.BoolVar(&teardownWait, "wait", false, "Wait until the order is Deleted (or the teardown is withdrawn)")
	tf.DurationVar(&teardownTimeout, "timeout", 90*time.Minute, "How long --wait waits (delete-claim-xr.yaml can take 45 minutes)")

	ordersCmd.AddCommand(ordersListCmd, ordersGetCmd, ordersWatchCmd, ordersCancelCmd, ordersTeardownCmd)
	rootCmd.AddCommand(templatesCmd, clustersCmd, orderCmd, ordersCmd)
}
