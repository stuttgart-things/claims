// Package orders is the client of machinery-order-service's REST API
// (docs/adr/0002-order-through-the-order-service.md): orders go through the
// service, which renders with the caller's token and opens the pull request
// with its own GitHub identity. claims never touches git for them.
package orders

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/stuttgart-things/claims/internal/apiauth"
	"github.com/stuttgart-things/claims/internal/templates"
)

// ServiceParams are the parameters machinery-order-service sets itself
// (its intake.Reserved, plus requested_by from the login). The service
// refuses an order that carries one of them ("parameter management_cluster
// is set by the service"), so claims never sends them: the form drops their
// template defaults, and -p/-f refuse them (claims#159).
var ServiceParams = []string{"order_id", "management_cluster", "source_path", "environment_config", "requested_by"}

// WithoutServiceParams returns p without the ServiceParams.
func WithoutServiceParams(p map[string]any) map[string]any {
	out := make(map[string]any, len(p))
	for k, v := range p {
		if !IsServiceParam(k) {
			out[k] = v
		}
	}
	return out
}

// IsServiceParam reports whether name is one of the ServiceParams.
func IsServiceParam(name string) bool {
	for _, s := range ServiceParams {
		if s == name {
			return true
		}
	}
	return false
}

// Client talks to one machinery-order-service.
type Client struct {
	BaseURL    string
	HTTPClient *http.Client
}

// New returns a client for baseURL using httpClient (which carries the auth).
func New(baseURL string, httpClient *http.Client) *Client {
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), HTTPClient: httpClient}
}

// CreateRequest is the body of POST /api/v1/orders.
type CreateRequest struct {
	Template          string         `json:"template"`
	Parameters        map[string]any `json:"parameters,omitempty"`
	ManagementCluster string         `json:"managementCluster"`
	Reason            string         `json:"reason,omitempty"`
	// AutoMerge asks the service to merge the pull request once its checks
	// pass; the service refuses (403) unless a rule of the cluster allows it.
	AutoMerge bool `json:"autoMerge,omitempty"`
	// Lifetime is how long the order lives, e.g. 7d (machinery-order-service
	// #30); empty = the cluster's default, if any.
	Lifetime string `json:"lifetime,omitempty"`
}

// Final phases: nothing more happens to the order without someone acting.
// Dismissed is a Failed or Cancelled order someone closed.
var Final = []string{"Ready", "Failed", "Cancelled", "Deleted", "Dismissed"}

// IsFinal reports whether phase is one of Final.
func IsFinal(phase string) bool {
	for _, p := range Final {
		if p == phase {
			return true
		}
	}
	return false
}

// WaitingForCapacity is the phase of an order that does not fit into its
// capacity pool yet (machinery-order-service ADR 0010); nothing is in git.
const WaitingForCapacity = "WaitingForCapacity"

// BeforeMerge reports whether an order in phase is not merged yet, so it can
// be cancelled (as the service's Phase.BeforeMerge).
func BeforeMerge(phase string) bool {
	switch phase {
	case "", "Ordered", "Placed", WaitingForCapacity, "PROpen":
		return true
	}
	return false
}

// Order is the part of an Order claims shows; Raw is the full object as the
// service sent it (for -o json).
type Order struct {
	Metadata struct {
		Name              string    `json:"name"`
		CreationTimestamp time.Time `json:"creationTimestamp"`
		ResourceVersion   string    `json:"resourceVersion,omitempty"`
		// Generation counts the changes of the spec; unlike ResourceVersion
		// it stays when only the status is written.
		Generation int64 `json:"generation,omitempty"`
	} `json:"metadata"`
	Spec struct {
		Template string `json:"template"`
		// Parameters as the orderer gave them; kept raw so that an odd
		// value never stops the order from decoding (see Name).
		Parameters  json.RawMessage `json:"parameters,omitempty"`
		RequestedBy string          `json:"requestedBy,omitempty"`
		Reason      string          `json:"reason,omitempty"`
		Placement   struct {
			ManagementCluster string `json:"managementCluster"`
		} `json:"placement"`
		Cancel    bool `json:"cancel,omitempty"`
		AutoMerge *struct {
			Rule string `json:"rule"`
			// ExpiresAt is the auto-merge rule's maxLifetime from the intake.
			ExpiresAt *time.Time `json:"expiresAt,omitempty"`
		} `json:"autoMerge,omitempty"`
		// Decision is the approval decision (machinery-order-service ADR 0007).
		Decision *Decision `json:"decision,omitempty"`
		// Lifetime is the order's lifetime (machinery-order-service #30).
		Lifetime *Lifetime `json:"lifetime,omitempty"`
		Teardown *struct {
			Attempt     int    `json:"attempt"`
			RequestedBy string `json:"requestedBy,omitempty"`
			Reason      string `json:"reason,omitempty"`
			AutoMerge   *struct {
				Rule string `json:"rule"`
			} `json:"autoMerge,omitempty"`
		} `json:"teardown,omitempty"`
		// Change is the latest change of the order (machinery-order-service
		// #67, ADR 0009).
		Change *ChangeSpec `json:"change,omitempty"`
		// Rendered is what the intake rendered; Revisions what each change
		// rendered. Only the parameters are read here.
		Rendered *struct {
			Parameters json.RawMessage `json:"parameters,omitempty"`
		} `json:"rendered,omitempty"`
		Revisions []struct {
			Attempt  int `json:"attempt"`
			Rendered struct {
				Parameters json.RawMessage `json:"parameters,omitempty"`
			} `json:"rendered"`
		} `json:"revisions,omitempty"`
	} `json:"spec"`
	Status struct {
		Phase    string `json:"phase,omitempty"`
		Message  string `json:"message,omitempty"`
		Delivery *struct {
			PullRequest *struct {
				Number int    `json:"number"`
				URL    string `json:"url"`
				State  string `json:"state"`
			} `json:"pullRequest,omitempty"`
			// MergeSHA is the commit on the base branch that brought the
			// order in.
			MergeSHA string `json:"mergeSHA,omitempty"`
		} `json:"delivery,omitempty"`
		// XRRef is the object the order built.
		XRRef *struct {
			Kind      string `json:"kind"`
			Name      string `json:"name"`
			Namespace string `json:"namespace,omitempty"`
		} `json:"xrRef,omitempty"`
		// Flux is whether Flux on the management cluster applied the merge.
		Flux *struct {
			LastAppliedRevision string `json:"lastAppliedRevision,omitempty"`
		} `json:"flux,omitempty"`
		Teardown *struct {
			Attempt  int    `json:"attempt"`
			Outcome  string `json:"outcome,omitempty"`
			Delivery *struct {
				PullRequest *struct {
					Number int    `json:"number"`
					URL    string `json:"url"`
					State  string `json:"state"`
				} `json:"pullRequest,omitempty"`
			} `json:"delivery,omitempty"`
		} `json:"teardown,omitempty"`
		// Change is the state of the latest change; Revision the change
		// attempt in effect (0 = as ordered).
		Change *struct {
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
			// Run is the resize run file the change writes; RunNote why
			// there is none although the size changes.
			Run     string `json:"run,omitempty"`
			RunNote string `json:"runNote,omitempty"`
		} `json:"change,omitempty"`
		Revision int `json:"revision,omitempty"`
		Live     *struct {
			Found         bool   `json:"found"`
			Ready         bool   `json:"ready"`
			StatusMessage string `json:"statusMessage,omitempty"`
			Address       string `json:"address,omitempty"`
		} `json:"live,omitempty"`
		History []struct {
			Phase   string    `json:"phase"`
			Time    time.Time `json:"time"`
			Message string    `json:"message,omitempty"`
			Event   string    `json:"event,omitempty"`
		} `json:"history,omitempty"`
		// ExpiresAt is when the order runs out (its lifetime or its
		// auto-merge rule's maxLifetime); nil when it does not.
		ExpiresAt  *time.Time `json:"expiresAt,omitempty"`
		Conditions []struct {
			Type    string `json:"type"`
			Status  string `json:"status"`
			Reason  string `json:"reason,omitempty"`
			Message string `json:"message,omitempty"`
		} `json:"conditions,omitempty"`
		// Capacity is where the order stands in its capacity pool; nil for
		// an order without one, or an older service.
		Capacity *Capacity `json:"capacity,omitempty"`
		// Usage is how to use what the order built (machinery-order-service
		// #72), written while the order is Ready (claims#157).
		Usage *Usage `json:"usage,omitempty"`
	} `json:"status"`

	Raw json.RawMessage `json:"-"`
}

// Capacity is an order's place in a capacity pool (machinery-order-service
// ADR 0010).
type Capacity struct {
	Pool         string            `json:"pool"`
	Demand       map[string]string `json:"demand,omitempty"`
	WaitingSince *time.Time        `json:"waitingSince,omitempty"`
	// Deadline is when a waiting order is cancelled.
	Deadline   *time.Time `json:"deadline,omitempty"`
	Position   int        `json:"position,omitempty"`
	Reason     string     `json:"reason,omitempty"`
	AdmittedAt *time.Time `json:"admittedAt,omitempty"`
}

// Lifetime is an order's lifetime (machinery-order-service #30, ADR 0008).
type Lifetime struct {
	// Requested is a Go duration as the service writes it (168h0m0s).
	Requested string    `json:"requested"`
	Source    string    `json:"source,omitempty"`
	Rule      string    `json:"rule,omitempty"`
	ExpiresAt time.Time `json:"expiresAt"`
	// StartedAt is when it was started anew after a wait for capacity.
	StartedAt  *time.Time `json:"startedAt,omitempty"`
	Limit      *time.Time `json:"limit,omitempty"`
	Extensions []struct {
		By string    `json:"by,omitempty"`
		At time.Time `json:"at"`
		To time.Time `json:"to"`
	} `json:"extensions,omitempty"`
}

// LifetimePolicy is a cluster's lifetime policy; durations as Go durations.
type LifetimePolicy struct {
	Default    string `json:"default,omitempty"`
	Max        string `json:"max,omitempty"`
	WarnBefore string `json:"warnBefore,omitempty"`
	Rules      []struct {
		Name      string   `json:"name"`
		Users     []string `json:"users,omitempty"`
		Groups    []string `json:"groups,omitempty"`
		Templates []string `json:"templates,omitempty"`
		Default   string   `json:"default,omitempty"`
		Max       string   `json:"max,omitempty"`
	} `json:"rules,omitempty"`
}

// LifetimePaused reports whether o's lifetime does not count now: o waits
// for capacity, or left the queue and its lifetime was not started anew yet
// (as the service's Order.LifetimePaused).
func (o *Order) LifetimePaused() bool {
	lt, c := o.Spec.Lifetime, o.Status.Capacity
	if lt == nil {
		return false
	}
	if o.Phase() == WaitingForCapacity {
		return true
	}
	return c != nil && c.WaitingSince != nil && c.AdmittedAt != nil && (lt.StartedAt == nil || lt.StartedAt.Before(*c.AdmittedAt))
}

// ExpiresAt is when o runs out: the earlier of its lifetime (unless
// LifetimePaused) and its
// auto-merge rule's maxLifetime, as the service computes it. Both are in
// the spec, so the answer of an extend already has the new expiry;
// status.expiresAt follows only once the controller ran (#117). Without
// either (an older service) status.expiresAt.
func (o *Order) ExpiresAt() *time.Time {
	var e *time.Time
	if lt := o.Spec.Lifetime; lt != nil && !lt.ExpiresAt.IsZero() && !o.LifetimePaused() {
		t := lt.ExpiresAt
		e = &t
	}
	if am := o.Spec.AutoMerge; am != nil && am.ExpiresAt != nil && (e == nil || am.ExpiresAt.Before(*e)) {
		t := *am.ExpiresAt
		e = &t
	}
	if e == nil && !o.LifetimePaused() {
		return o.Status.ExpiresAt
	}
	return e
}

// Usage is an order's usage text: Markdown, never secrets. Text joins the
// user-facing parts; Parts keeps them apart (platform parts only for the
// platform team: the service drops them for everyone else).
type Usage struct {
	Text  string      `json:"text"`
	Error string      `json:"error,omitempty"`
	Parts []UsagePart `json:"parts,omitempty"`
}

// UsagePart is one part of a usage text (template, cluster, runtime).
type UsagePart struct {
	Kind     string `json:"kind"`
	Audience string `json:"audience,omitempty"`
	Title    string `json:"title,omitempty"`
	Text     string `json:"text"`
}

// UsageText is the usage text to show: only while the order is Ready, nil
// when there is none (older service, template without usage).
func (o *Order) UsageText() *Usage {
	u := o.Status.Usage
	if o.Phase() != "Ready" || u == nil {
		return nil
	}
	if strings.TrimSpace(u.Text) == "" && len(u.Parts) == 0 {
		return nil
	}
	return u
}

// ID is the order ID.
func (o *Order) ID() string { return o.Metadata.Name }

// Phase is the phase, "Pending" while the service has not set one yet.
func (o *Order) Phase() string {
	if o.Status.Phase == "" {
		return "Pending"
	}
	return o.Status.Phase
}

// PRURL is the pull request's URL, "" before there is one.
func (o *Order) PRURL() string {
	if d := o.Status.Delivery; d != nil && d.PullRequest != nil {
		return d.PullRequest.URL
	}
	return ""
}

// TeardownPRURL is the teardown pull request's URL, "" before there is one.
func (o *Order) TeardownPRURL() string {
	if t := o.Status.Teardown; t != nil && t.Delivery != nil && t.Delivery.PullRequest != nil {
		return t.Delivery.PullRequest.URL
	}
	return ""
}

// TeardownOutcome is the outcome of the current teardown request: "" while
// it runs or when none was asked for, else Withdrawn, Failed or Deleted.
func (o *Order) TeardownOutcome() string {
	t, st := o.Spec.Teardown, o.Status.Teardown
	if t == nil || st == nil || st.Attempt != t.Attempt {
		return ""
	}
	return st.Outcome
}

// TearingDown reports whether a teardown was asked for and has no outcome
// yet, so Ready is not where the order stops.
func (o *Order) TearingDown() bool {
	return o.Spec.Teardown != nil && o.TeardownOutcome() == ""
}

// ChangeSpec is spec.change of an order.
type ChangeSpec struct {
	Attempt     int             `json:"attempt"`
	RequestedBy string          `json:"requestedBy,omitempty"`
	Reason      string          `json:"reason,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
	AutoMerge   *struct {
		Rule string `json:"rule"`
	} `json:"autoMerge,omitempty"`
	Decision *Decision `json:"decision,omitempty"`
	// Run is the window of the VM resize run (machinery-order-service
	// ADR 0009): when the new size is applied in the guest.
	Run *ChangeRun `json:"run,omitempty"`
}

// ChangeRun is the window of a VM resize run; NotBefore and Expires are
// unset with reboot none.
type ChangeRun struct {
	Reboot    string     `json:"reboot"`
	NotBefore *time.Time `json:"notBefore,omitempty"`
	Expires   *time.Time `json:"expires,omitempty"`
}

// Reboot modes of a resize run.
var RebootModes = []string{"now", "evening", "at", "none"}

// ChangePRURL is the change pull request's URL, "" before there is one.
func (o *Order) ChangePRURL() string {
	if c := o.Status.Change; c != nil && c.Delivery != nil && c.Delivery.PullRequest != nil {
		return c.Delivery.PullRequest.URL
	}
	return ""
}

// ChangeOutcome is the outcome of the latest change: "" while it runs or
// when none was asked for, else Changed, Withdrawn or Failed.
func (o *Order) ChangeOutcome() string {
	c, st := o.Spec.Change, o.Status.Change
	if c == nil || st == nil || st.Attempt != c.Attempt {
		return ""
	}
	return st.Outcome
}

// Changing reports whether a change was asked for and has no outcome yet.
func (o *Order) Changing() bool {
	return o.Spec.Change != nil && o.ChangeOutcome() == ""
}

// CurrentParameters are the parameters the order is built with now: the
// render of the change in effect, else the intake's render, else what the
// orderer gave (older services).
func (o *Order) CurrentParameters() map[string]any {
	raw := o.Spec.Parameters
	if r := o.Spec.Rendered; r != nil && len(r.Parameters) > 0 {
		raw = r.Parameters
	}
	for _, rv := range o.Spec.Revisions {
		if rv.Attempt == o.Status.Revision && o.Status.Revision > 0 && len(rv.Rendered.Parameters) > 0 {
			raw = rv.Rendered.Parameters
		}
	}
	p := map[string]any{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &p)
	}
	return p
}

// Name is the order's name parameter (spec.parameters.name), "" if none.
func (o *Order) Name() string {
	var p map[string]any
	if len(o.Spec.Parameters) == 0 || json.Unmarshal(o.Spec.Parameters, &p) != nil {
		return ""
	}
	name, _ := p["name"].(string)
	return name
}

// XRKind and XRName are the built object's kind and name, "" before the
// service knows them.
func (o *Order) XRKind() string {
	if r := o.Status.XRRef; r != nil {
		return r.Kind
	}
	return ""
}

// XRName: see XRKind.
func (o *Order) XRName() string {
	if r := o.Status.XRRef; r != nil {
		return r.Name
	}
	return ""
}

// MergeSHA is the merge commit, "" before the merge.
func (o *Order) MergeSHA() string {
	if d := o.Status.Delivery; d != nil {
		return d.MergeSHA
	}
	return ""
}

// Address is what machinery reports for the live resource (a VM's IP).
func (o *Order) Address() string {
	if l := o.Status.Live; l != nil {
		return l.Address
	}
	return ""
}

func decodeOrder(raw []byte) (*Order, error) {
	o := &Order{}
	if err := json.Unmarshal(raw, o); err != nil {
		return nil, fmt.Errorf("decode order: %w", err)
	}
	o.Raw = append(json.RawMessage(nil), raw...)
	return o, nil
}

// Cluster is a management cluster orders can go to.
type Cluster struct {
	Name       string `json:"name"`
	Lab        string `json:"lab,omitempty"`
	Cordoned   bool   `json:"cordoned"`
	Repository string `json:"repository,omitempty"`
	OrdersPath string `json:"ordersPath,omitempty"`
	// AutoMerge says who may order with --auto-merge on this cluster.
	AutoMerge *AutoMerge `json:"autoMerge,omitempty"`
	// Lifetime is how long orders live there (machinery-order-service #30);
	// nil = no expiry.
	Lifetime *LifetimePolicy `json:"lifetime,omitempty"`
	// AllowedKinds are the XR kinds the cluster takes; empty = every kind
	// (claims#141).
	AllowedKinds []string `json:"allowedKinds,omitempty"`
	// TargetClusters says who may name which clusters in an order's
	// cluster parameters; nil or no rules = only admins (claims#167).
	TargetClusters *TargetClusters `json:"targetClusters,omitempty"`
	// Raw is the cluster as the service sent it (for -o json).
	Raw json.RawMessage `json:"-"`
}

// TargetClusters are a cluster's rules for the clusters an order may name
// (machinery-order-service#106).
type TargetClusters struct {
	// Parameters name clusters; empty = [clusters].
	Parameters []string            `json:"parameters,omitempty"`
	Rules      []TargetClusterRule `json:"rules,omitempty"`
}

// Params are the parameters that name clusters, [clusters] by default.
func (t *TargetClusters) Params() []string {
	if t == nil || len(t.Parameters) == 0 {
		return []string{"clusters"}
	}
	return t.Parameters
}

// TargetClusterRule lets some users and groups name some clusters.
type TargetClusterRule struct {
	Name      string   `json:"name"`
	Users     []string `json:"users,omitempty"`
	Groups    []string `json:"groups,omitempty"`
	Clusters  []string `json:"clusters"`
	Templates []string `json:"templates,omitempty"`
}

// String is the rule in one line, e.g.
// "abnahme-106: user:default/mcfly; clusters apps-dev; templates minio-bucket".
func (r TargetClusterRule) String() string {
	who := strings.Join(append(append([]string{}, r.Users...), r.Groups...), ", ")
	if who == "" {
		who = "nobody"
	}
	parts := []string{who, "clusters " + strings.Join(r.Clusters, ", ")}
	if len(r.Templates) > 0 {
		parts = append(parts, "templates "+strings.Join(r.Templates, ", "))
	}
	return r.Name + ": " + strings.Join(parts, "; ")
}

// AutoMerge are a cluster's auto-merge rules.
type AutoMerge struct {
	Method string          `json:"method,omitempty"`
	Rules  []AutoMergeRule `json:"rules,omitempty"`
}

// AutoMergeRule allows auto-merge for some orderers, templates and
// parameter values.
type AutoMergeRule struct {
	Name       string              `json:"name"`
	Users      []string            `json:"users,omitempty"`
	Groups     []string            `json:"groups,omitempty"`
	Templates  []string            `json:"templates,omitempty"`
	Parameters map[string][]string `json:"parameters,omitempty"`
	// Actions: order, teardown, change; empty = order only.
	Actions []string `json:"actions,omitempty"`
}

// String is the rule in one line, e.g.
// "persona-test-vms: group:default/ai-personas; templates vm; size=small".
func (r AutoMergeRule) String() string {
	parts := []string{strings.Join(append(append([]string{}, r.Users...), r.Groups...), ", ")}
	if len(r.Templates) > 0 {
		parts = append(parts, "templates "+strings.Join(r.Templates, ", "))
	}
	keys := make([]string, 0, len(r.Parameters))
	for k := range r.Parameters {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		parts = append(parts, k+"="+strings.Join(r.Parameters[k], "|"))
	}
	if len(r.Actions) > 0 {
		parts = append(parts, "for "+strings.Join(r.Actions, ", "))
	}
	return r.Name + ": " + strings.Join(parts, "; ")
}

func (c *Client) do(method, path string, body any, want int) ([]byte, error) {
	var rd *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(raw)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, c.BaseURL+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("order service: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != want {
		return nil, templates.ServiceStatusError(resp, apiauth.OrderServiceHint)
	}
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(resp.Body); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Create places an order.
func (c *Client) Create(req CreateRequest) (*Order, error) {
	raw, err := c.do(http.MethodPost, "/api/v1/orders", req, http.StatusCreated)
	if err != nil {
		return nil, err
	}
	return decodeOrder(raw)
}

// Decision is spec.decision: who approved or rejected the order.
type Decision struct {
	Decision string    `json:"decision"` // Approved or Rejected
	By       string    `json:"by"`
	At       time.Time `json:"at"`
	Rule     string    `json:"rule,omitempty"`
	Comment  string    `json:"comment,omitempty"`
}

// ListOptions narrow a list.
type ListOptions struct {
	Mine bool
	// Approvable lists only the orders the caller may approve now.
	Approvable bool
	// All lists Dismissed orders as well; the service lists only what the
	// caller may see either way.
	All     bool
	Phase   string
	Cluster string
}

// List returns the orders the caller may see, newest first.
func (c *Client) List(opt ListOptions) ([]*Order, error) {
	q := url.Values{}
	if opt.Mine {
		q.Set("mine", "true")
	}
	if opt.All {
		q.Set("all", "true")
	}
	if opt.Approvable {
		q.Set("approvable", "true")
	}
	if opt.Phase != "" {
		q.Set("phase", opt.Phase)
	}
	if opt.Cluster != "" {
		q.Set("cluster", opt.Cluster)
	}
	path := "/api/v1/orders"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	raw, err := c.do(http.MethodGet, path, nil, http.StatusOK)
	if err != nil {
		return nil, err
	}
	var list struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("decode orders: %w", err)
	}
	out := make([]*Order, 0, len(list.Items))
	for _, it := range list.Items {
		o, err := decodeOrder(it)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, nil
}

// Get reads one order.
func (c *Client) Get(id string) (*Order, error) {
	raw, err := c.do(http.MethodGet, "/api/v1/orders/"+url.PathEscape(id), nil, http.StatusOK)
	if err != nil {
		return nil, err
	}
	return decodeOrder(raw)
}

// TeardownRequest is the body of POST /api/v1/orders/{id}/teardown.
type TeardownRequest struct {
	Reason    string `json:"reason,omitempty"`
	AutoMerge bool   `json:"autoMerge,omitempty"`
	// ResourceVersion, when set, must still be the order's (409 otherwise).
	ResourceVersion string `json:"resourceVersion,omitempty"`
}

// DismissRequest is the body of POST /api/v1/orders/{id}/dismiss.
type DismissRequest struct {
	Reason string `json:"reason,omitempty"`
	// ResourceVersion, when set, must still be the order's (409 otherwise).
	ResourceVersion string `json:"resourceVersion,omitempty"`
}

// Dismiss closes a Failed or Cancelled order of which nothing is left
// : phase Dismissed, hidden from the default
// lists. The service checks itself that no file, branch, PR or XR of the
// order is left (409 names what is) and answers 200 for an order that is
// Dismissed already.
func (c *Client) Dismiss(id string, req DismissRequest) (*Order, error) {
	raw, err := c.do(http.MethodPost, "/api/v1/orders/"+url.PathEscape(id)+"/dismiss", req, http.StatusOK)
	if err != nil {
		return nil, err
	}
	return decodeOrder(raw)
}

// Teardown asks to remove what a merged order built: the service opens a
// delete-claim pull request (machinery-order-service ADR 0003).
func (c *Client) Teardown(id string, req TeardownRequest) (*Order, error) {
	raw, err := c.do(http.MethodPost, "/api/v1/orders/"+url.PathEscape(id)+"/teardown", req, http.StatusAccepted)
	if err != nil {
		return nil, err
	}
	return decodeOrder(raw)
}

// ChangeRequest is the body of POST /api/v1/orders/{id}/change.
type ChangeRequest struct {
	// Parameters are only the parameters to change, name to new value.
	Parameters map[string]any `json:"parameters"`
	Reason     string         `json:"reason,omitempty"`
	AutoMerge  bool           `json:"autoMerge,omitempty"`
	// ResourceVersion, when set, must still be the order's (409 otherwise).
	ResourceVersion string `json:"resourceVersion,omitempty"`
	// Reboot is when a VM's new size is applied in the guest: now,
	// evening (the service's default), at (from RebootAt) or none.
	Reboot   string     `json:"reboot,omitempty"`
	RebootAt *time.Time `json:"rebootAt,omitempty"`
}

// ResizeKinds are the kinds whose change brings a resize run.
var ResizeKinds = map[string]bool{"NativeProxmoxVM": true, "NativeVsphereVM": true}

// Resizable reports whether a change of o may bring a resize run.
func (o *Order) Resizable() bool {
	return o.Status.XRRef != nil && ResizeKinds[o.Status.XRRef.Kind]
}

// Change asks to change parameters of a Ready order: the service opens a
// change-claim pull request (machinery-order-service ADR 0009).
func (c *Client) Change(id string, req ChangeRequest) (*Order, error) {
	raw, err := c.do(http.MethodPost, "/api/v1/orders/"+url.PathEscape(id)+"/change", req, http.StatusAccepted)
	if err != nil {
		return nil, err
	}
	return decodeOrder(raw)
}

// ExtendRequest is the body of POST /api/v1/orders/{id}/extend.
type ExtendRequest struct {
	// Lifetime is the new lifetime from now, e.g. 7d.
	Lifetime string `json:"lifetime,omitempty"`
	// Until is the new expiry instead.
	Until *time.Time `json:"until,omitempty"`
}

// Extend moves the expiry of an order with a lifetime later; empty = by
// the lifetime it was given, up to its limit (machinery-order-service #30).
func (c *Client) Extend(id string, req ExtendRequest) (*Order, error) {
	raw, err := c.do(http.MethodPost, "/api/v1/orders/"+url.PathEscape(id)+"/extend", req, http.StatusOK)
	if err != nil {
		return nil, err
	}
	return decodeOrder(raw)
}

// ApproveRequest is the body of POST /api/v1/orders/{id}/approve. The
// service takes the decider from the token.
type ApproveRequest struct {
	Comment string `json:"comment,omitempty"`
	// ResourceVersion, when set, must still be the order's (409 otherwise).
	ResourceVersion string `json:"resourceVersion,omitempty"`
}

// RejectRequest is the body of POST /api/v1/orders/{id}/reject.
type RejectRequest struct {
	Reason          string `json:"reason"`
	ResourceVersion string `json:"resourceVersion,omitempty"`
}

// Approve approves an order in PROpen: the service merges its pull request
// once its checks pass (machinery-order-service ADR 0007).
func (c *Client) Approve(id string, req ApproveRequest) (*Order, error) {
	raw, err := c.do(http.MethodPost, "/api/v1/orders/"+url.PathEscape(id)+"/approve", req, http.StatusAccepted)
	if err != nil {
		return nil, err
	}
	return decodeOrder(raw)
}

// Reject rejects an order in PROpen: the service closes its pull request
// and the order ends Cancelled.
func (c *Client) Reject(id string, req RejectRequest) (*Order, error) {
	raw, err := c.do(http.MethodPost, "/api/v1/orders/"+url.PathEscape(id)+"/reject", req, http.StatusAccepted)
	if err != nil {
		return nil, err
	}
	return decodeOrder(raw)
}

// Cancel asks to withdraw an order (before its merge).
func (c *Client) Cancel(id string) (*Order, error) {
	return c.CancelWith(id, CancelRequest{})
}

// CancelRequest is the body of POST /api/v1/orders/{id}/cancel.
type CancelRequest struct {
	// ResourceVersion, when set, must still be the order's (409 otherwise).
	ResourceVersion string `json:"resourceVersion,omitempty"`
}

// CancelWith is Cancel with a body (resourceVersion).
func (c *Client) CancelWith(id string, req CancelRequest) (*Order, error) {
	var body any
	if req != (CancelRequest{}) {
		body = req
	}
	raw, err := c.do(http.MethodPost, "/api/v1/orders/"+url.PathEscape(id)+"/cancel", body, http.StatusAccepted)
	if err != nil {
		var ae *templates.APIError
		// 200: it was cancelled already.
		if asAPIError(err, &ae) && ae.Status == http.StatusOK {
			return c.Get(id)
		}
		return nil, err
	}
	return decodeOrder(raw)
}

// Clusters lists the management clusters.
func (c *Client) Clusters() ([]Cluster, error) {
	raw, err := c.do(http.MethodGet, "/api/v1/management-clusters", nil, http.StatusOK)
	if err != nil {
		return nil, err
	}
	var list struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("decode clusters: %w", err)
	}
	out := make([]Cluster, 0, len(list.Items))
	for _, item := range list.Items {
		c := Cluster{Raw: append(json.RawMessage(nil), item...)}
		if err := json.Unmarshal(item, &c); err != nil {
			return nil, fmt.Errorf("decode clusters: %w", err)
		}
		out = append(out, c)
	}
	return out, nil
}

func asAPIError(err error, target **templates.APIError) bool {
	ae, ok := err.(*templates.APIError)
	if ok {
		*target = ae
	}
	return ok
}
