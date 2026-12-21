package cmd

// claims orders change (machinery-order-service#67, ADR 0009): change
// parameters of a Ready order placed through machinery-order-service. The
// service renders the change with the caller's login, merges only the
// difference into the order's file and opens a change-claim/<xr> pull
// request; approval and auto-merge follow the cluster's rules with
// actions: [change]. claims only passes the request on: which parameters
// may change (the template's changeable) and who may change them is the
// service's answer.
//
// Not the same as claims change (claims#94), which changes a VM claim in
// the fleet repository through dispatch-change-claim.yaml, ordered or not.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"

	"github.com/stuttgart-things/claims/internal/orders"
	"github.com/stuttgart-things/claims/internal/params"
	"github.com/stuttgart-things/claims/internal/templates"
)

var (
	orderChangeParams    []string
	orderChangeReason    string
	orderChangeAutoMerge bool
	orderChangeWait      bool
	orderChangeTimeout   time.Duration
	orderChangeReboot    string
	orderChangeRebootAt  string
)

var ordersChangeCmd = &cobra.Command{
	Use:   "change <id>",
	Short: "Change parameters of a Ready order (e.g. a VM's size) through a change-claim pull request",
	Long: `Asks machinery-order-service to change parameters of a Ready order. Only
parameters the template marks changeable can change (claims orders get
shows them); the service renders the change with your login and opens a
change-claim/<name> pull request with only the difference. Once it is
merged, Flux applies it and the order is Ready again: ChangePROpen,
Changing, Ready.

Whoever may see the order may change it. An approver decides it (claims
orders pending/approve/reject, Backstage /approvals) where a rule of the
cluster covers changes, else a human merges. --auto-merge lets the service
merge it once its checks pass, only for the orderer and only where a rule
with "for change" covers the order after the change (claims clusters).

Without -p and on a terminal, claims asks for the new values.`,
	Example: `  claims orders change ord-0123456789ab -p size=large --reason "needs more memory"
  claims orders change ord-0123456789ab -p size=medium --auto-merge --wait
  claims orders change ord-0123456789ab`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		exitOn(runOrdersChange(os.Stdout, args[0]))
	},
}

func runOrdersChange(out io.Writer, id string) error {
	if err := checkOutput(); err != nil {
		return err
	}
	p, err := params.ParseInlineParams(orderChangeParams)
	if err != nil {
		return usagef("-p: %v", err)
	}
	if err := refuseServiceParams(p); err != nil {
		return err
	}
	reboot, rebootAt, err := rebootRequest(orderChangeReboot, orderChangeRebootAt)
	if err != nil {
		return err
	}
	interactive := interactiveMode()
	if len(p) == 0 && !interactive {
		return usagef("name at least one parameter to change: -p name=value (claims orders get %s shows the changeable ones)", id)
	}
	svc, err := resolveOrderService()
	if err != nil {
		return err
	}
	o, err := svc.client.Get(id)
	if err != nil {
		return err
	}
	if o.Phase() != "Ready" {
		return fmt.Errorf("order %s is %s: only a Ready order can be changed", id, o.Phase())
	}
	// The template's changeable parameters, from the caller's catalog. A
	// caller who may see the order but not order the template has no
	// catalog entry: then the service alone decides.
	var tmpl *templates.ClaimTemplate
	if ct, err := svc.catalog.Template(o.Spec.Template); err == nil {
		tmpl = &ct.Template
	} else if interactive && len(p) == 0 {
		return fmt.Errorf("reading template %s: %w; name the parameters with -p name=value", o.Spec.Template, err)
	}
	current := o.CurrentParameters()
	if tmpl != nil {
		p = typedParams(tmpl, p)
		if err := checkChangeable(tmpl, p); err != nil {
			return err
		}
	}
	if interactive {
		if len(p) == 0 {
			if p, err = askChange(tmpl, current); err != nil {
				return err
			}
		}
		if orderChangeReason == "" {
			if err := huh.NewInput().Title("Reason (optional)").Description("Shown in the change pull request").Value(&orderChangeReason).Run(); err != nil {
				return err
			}
		}
		if o.Resizable() && reboot == "" {
			reboot = "evening"
			if err := huh.NewSelect[string]().Title("When should a new VM size reach the guest?").
				Description("The resize run restarts the VM and grows its filesystems once Flux applied the change (--reboot at --reboot-at <time> for another time).").
				Options(
					huh.NewOption("This evening, 19:00-22:00 Europe/Berlin", "evening"),
					huh.NewOption("Right after the merge", "now"),
					huh.NewOption("Not at all: I restart the VM myself", "none"),
				).Value(&reboot).Run(); err != nil {
				return err
			}
		}
		ok := false
		title := "Change order " + id + ": " + changeSummary(current, p) + "?"
		if orderChangeAutoMerge {
			title += " (auto-merge)"
		}
		if err := huh.NewConfirm().Title(title).
			Description("A change-claim pull request carries the change; merging it applies it (a VM may restart).").
			Affirmative("Change it").Negative("Keep it").Value(&ok).Run(); err != nil {
			return err
		}
		if !ok {
			return errAborted
		}
	}
	o, err = svc.client.Change(id, orders.ChangeRequest{
		Parameters: p, Reason: strings.TrimSpace(orderChangeReason), AutoMerge: orderChangeAutoMerge, ResourceVersion: o.Metadata.ResourceVersion,
		Reboot: reboot, RebootAt: rebootAt,
	})
	if err != nil {
		return err
	}
	verbose := outputFlag != "json"
	attempt := 0
	if c := o.Spec.Change; c != nil {
		attempt = c.Attempt
	}
	if verbose {
		how := "an approver decides it (claims orders approve/reject) or a human merges it"
		if c := o.Spec.Change; c != nil && c.AutoMerge != nil {
			how = "the service merges it once its checks pass (rule " + c.AutoMerge.Rule + ")"
		}
		_, _ = fmt.Fprintf(out, "Change %d requested for %s (%s): a change-claim pull request follows, %s.\n", attempt, id, changeSummary(current, p), how)
		if c := o.Spec.Change; c != nil && c.Run != nil {
			_, _ = fmt.Fprintf(out, "Resize run: %s (only if the size changes).\n", runWindow(c.Run))
		}
	}
	if orderChangeWait {
		o, err = watchChange(out, svc.client, id, attempt, orderChangeTimeout, watchInterval, verbose)
		if err != nil {
			return err
		}
	}
	if !verbose {
		return writeRaw(out, o.Raw)
	}
	if !orderChangeWait {
		_, _ = fmt.Fprintf(out, "Follow it: claims orders watch %s\n", id)
	}
	return nil
}

// changeableParams are the template's parameters an order may change.
func changeableParams(t *templates.ClaimTemplate) []templates.Parameter {
	var out []templates.Parameter
	for _, p := range t.Spec.Parameters {
		if p.Changeable && !p.Fixed && !orders.IsServiceParam(p.Name) {
			out = append(out, p)
		}
	}
	return out
}

// checkChangeable refuses parameters the template does not let change, so
// the mistake shows before a round trip (the service refuses them too).
func checkChangeable(t *templates.ClaimTemplate, p map[string]any) error {
	ok := map[string]bool{}
	var names []string
	for _, c := range changeableParams(t) {
		ok[c.Name] = true
		names = append(names, c.Name)
	}
	if len(names) == 0 {
		return fmt.Errorf("template %s has no changeable parameters: its orders cannot be changed", t.Metadata.Name)
	}
	var bad []string
	for k := range p {
		if !ok[k] {
			bad = append(bad, k)
		}
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		return usagef("%s cannot be changed (changeable: %s)", strings.Join(bad, ", "), strings.Join(names, ", "))
	}
	return nil
}

// typedParams turns -p strings into the template's types (integer,
// boolean), so that "8" is the 8 the order was built with.
func typedParams(t *templates.ClaimTemplate, p map[string]any) map[string]any {
	types := map[string]string{}
	for _, prm := range t.Spec.Parameters {
		types[prm.Name] = prm.Type
	}
	out := make(map[string]any, len(p))
	for k, v := range p {
		out[k] = typedValue(types[k], v)
	}
	return out
}

func typedValue(typ string, v any) any {
	s, ok := v.(string)
	if !ok {
		return v
	}
	switch typ {
	case "integer":
		if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
			return n
		}
	case "boolean":
		if b, err := strconv.ParseBool(strings.TrimSpace(s)); err == nil {
			return b
		}
	}
	return v
}

// askChange asks for the new values of the changeable parameters, each
// starting at its current value; only the ones that differ are returned.
func askChange(t *templates.ClaimTemplate, current map[string]any) (map[string]any, error) {
	if t == nil {
		return nil, errors.New("the template is unknown: name the parameters with -p name=value")
	}
	cs := changeableParams(t)
	if len(cs) == 0 {
		return nil, fmt.Errorf("template %s has no changeable parameters: its orders cannot be changed", t.Metadata.Name)
	}
	values := make([]string, len(cs))
	var fields []huh.Field
	for i, c := range cs {
		values[i] = valueText(current[c.Name])
		title := firstNonEmpty(c.Title, c.Name)
		desc := "now: " + firstNonEmpty(values[i], "(default)")
		if len(c.Enum) > 0 {
			opts := make([]huh.Option[string], 0, len(c.Enum))
			for _, e := range c.Enum {
				opts = append(opts, huh.NewOption(e, e))
			}
			fields = append(fields, huh.NewSelect[string]().Title(title).Description(desc).Options(opts...).Value(&values[i]))
			continue
		}
		fields = append(fields, huh.NewInput().Title(title).Description(desc).Value(&values[i]))
	}
	if err := huh.NewForm(huh.NewGroup(fields...)).Run(); err != nil {
		return nil, err
	}
	out := map[string]any{}
	for i, c := range cs {
		v := typedValue(c.Type, values[i])
		if values[i] == valueText(current[c.Name]) {
			continue
		}
		out[c.Name] = v
	}
	if len(out) == 0 {
		return nil, errors.New("nothing changed")
	}
	return out, nil
}

func valueText(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

// changeSummary is "size: small -> large, cpu: 2 -> 4".
func changeSummary(current, p map[string]any) string {
	keys := make([]string, 0, len(p))
	for k := range p {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		old := "(default)"
		if v, ok := current[k]; ok {
			old = valueText(v)
		}
		parts = append(parts, fmt.Sprintf("%s: %s -> %v", k, old, p[k]))
	}
	return strings.Join(parts, ", ")
}

// changeRow is the Change row of claims orders get.
func changeRow(o *orders.Order) string {
	c := o.Spec.Change
	if c == nil {
		return ""
	}
	s := fmt.Sprintf("%d, requested by %s", c.Attempt, firstNonEmpty(c.RequestedBy, "n/a"))
	var asked map[string]any
	if len(c.Parameters) > 0 && json.Unmarshal(c.Parameters, &asked) == nil && len(asked) > 0 {
		keys := make([]string, 0, len(asked))
		for k := range asked {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		kv := make([]string, 0, len(keys))
		for _, k := range keys {
			kv = append(kv, fmt.Sprintf("%s=%v", k, asked[k]))
		}
		s += " (" + strings.Join(kv, ", ") + ")"
	}
	if c.AutoMerge != nil {
		s += ", auto-merge rule " + c.AutoMerge.Rule
	}
	if d := c.Decision; d != nil {
		s += ", " + strings.ToLower(d.Decision) + " by " + d.By
	}
	if outcome := o.ChangeOutcome(); outcome != "" {
		s += ", " + strings.ToLower(outcome)
	}
	return s
}

// changeWhy is the condition Change's message, else status.message.
func changeWhy(o *orders.Order) string {
	for _, c := range o.Status.Conditions {
		if c.Type == "Change" && c.Message != "" {
			return c.Message
		}
	}
	return o.Status.Message
}

// watchChange follows change attempt of order id until it has an
// outcome: Changed is the end, Withdrawn and Failed are errors.
func watchChange(out io.Writer, c *orders.Client, id string, attempt int, timeout, interval time.Duration, verbose bool) (*orders.Order, error) {
	deadline := time.Now().Add(timeout)
	last, lastMsg := "", ""
	for {
		o, err := c.Get(id)
		if err != nil {
			return nil, err
		}
		if ph := o.Phase(); verbose && (ph != last || o.Status.Message != lastMsg) {
			line := fmt.Sprintf("%s  %-12s %s", time.Now().UTC().Format("15:04:05"), ph, o.Status.Message)
			if ph == "ChangePROpen" && ph != last && o.ChangePRURL() != "" {
				switch ch := o.Spec.Change; {
				case ch != nil && ch.AutoMerge != nil:
					line += "  " + o.ChangePRURL() + " (auto-merge once its checks pass)"
				default:
					line += "  " + o.ChangePRURL() + " (waits for an approval or a merge: claims orders approve|reject " + id + ")"
				}
			}
			_, _ = fmt.Fprintln(out, strings.TrimRight(line, " "))
			last, lastMsg = ph, o.Status.Message
		}
		st := o.Status.Change
		if st != nil && st.Attempt == attempt && st.Outcome != "" {
			if st.Outcome == "Changed" {
				return o, nil
			}
			return o, fmt.Errorf("change %d of order %s %s: %s", attempt, id, strings.ToLower(st.Outcome), changeWhy(o))
		}
		if orders.IsFinal(o.Phase()) && o.Phase() != "Ready" {
			return o, fmt.Errorf("order %s ended %s: %s", id, o.Phase(), o.Status.Message)
		}
		if time.Now().After(deadline) {
			return o, fmt.Errorf("change of order %s is still %s after %s (claims orders watch %s goes on)", id, o.Phase(), timeout, id)
		}
		time.Sleep(interval)
	}
}

func init() {
	addOrderServiceFlags(ordersChangeCmd)
	addOutputFlag(ordersChangeCmd)
	f := ordersChangeCmd.Flags()
	f.BoolVar(&orderNonInter, "non-interactive", false, "Never ask (default without a terminal)")
	f.StringArrayVarP(&orderChangeParams, "param", "p", nil, "Parameter to change, key=value (repeatable)")
	f.StringVar(&orderChangeReason, "reason", "", "Why, shown in the change pull request")
	f.BoolVar(&orderChangeAutoMerge, "auto-merge", false, "Let the service merge the change pull request once its checks pass (orderer only, where a rule allows changes)")
	f.BoolVar(&orderChangeWait, "wait", false, "Wait until the change is applied and the order is Ready again (or the change is withdrawn)")
	f.DurationVar(&orderChangeTimeout, "timeout", 60*time.Minute, "How long --wait waits")
	f.StringVar(&orderChangeReboot, "reboot", "", "VM resize: when the new size reaches the guest -- now, evening (the service's default, 19:00-22:00 Europe/Berlin), at or none")
	f.StringVar(&orderChangeRebootAt, "reboot-at", "", "With --reboot at: start time, RFC 3339 or local 2006-01-02T15:04 (at most 30 days ahead)")
	ordersCmd.AddCommand(ordersChangeCmd)
}

// rebootRequest checks --reboot/--reboot-at; --reboot-at alone means at.
// The service checks the window itself (400).
func rebootRequest(mode, at string) (string, *time.Time, error) {
	mode = strings.TrimSpace(strings.ToLower(mode))
	at = strings.TrimSpace(at)
	if at != "" && mode == "" {
		mode = "at"
	}
	if mode != "" && !slices.Contains(orders.RebootModes, mode) {
		return "", nil, usagef("--reboot %q: one of %s", mode, strings.Join(orders.RebootModes, ", "))
	}
	if mode == "at" && at == "" {
		return "", nil, usagef("--reboot at needs --reboot-at <time>")
	}
	if at == "" {
		return mode, nil, nil
	}
	if mode != "at" {
		return "", nil, usagef("--reboot-at only with --reboot at")
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04"} {
		var t time.Time
		var err error
		if layout == time.RFC3339 {
			t, err = time.Parse(layout, at)
		} else {
			t, err = time.ParseInLocation(layout, at, time.Local)
		}
		if err == nil {
			return mode, &t, nil
		}
	}
	return "", nil, usagef("--reboot-at %q: want RFC 3339 (2026-12-22T07:30:00+01:00) or local 2026-12-22T07:30", at)
}

// runWindow describes a resize run's window in local time.
func runWindow(r *orders.ChangeRun) string {
	if r == nil {
		return ""
	}
	if r.Reboot == "none" || r.NotBefore == nil || r.Expires == nil {
		return "none -- restart the VM and grow its filesystems yourself"
	}
	const f = "2006-01-02 15:04"
	nb, ex := r.NotBefore.Local(), r.Expires.Local()
	end := ex.Format(f)
	if nb.Format("2006-01-02") == ex.Format("2006-01-02") {
		end = ex.Format("15:04")
	}
	return fmt.Sprintf("%s, %s - %s %s", r.Reboot, nb.Format(f), end, ex.Format("MST"))
}

// runRow is the resize run of the latest change for orders get.
func runRow(o *orders.Order) string {
	c := o.Spec.Change
	if c == nil || c.Run == nil {
		return ""
	}
	text := runWindow(c.Run)
	if s := o.Status.Change; s != nil && s.Attempt == c.Attempt {
		switch {
		case s.Outcome == "Withdrawn" || s.Outcome == "Failed":
			// no run of this attempt was merged (#122)
			text = "none: change " + strings.ToLower(s.Outcome)
		case s.Run != "":
			text += " (" + s.Run + ")"
		case s.RunNote != "":
			text = "none: " + s.RunNote
		}
	}
	return text
}
