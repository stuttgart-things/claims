package cmd

// Order lifetime (machinery-order-service#30, ADR 0008): claims order
// --lifetime, claims orders extend, the expiry in orders list/get and the
// clusters' policy. The service decides; claims only passes it on.

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/stuttgart-things/claims/internal/orders"
)

var (
	orderLifetime  string
	extendLifetime string
	extendUntil    string
)

var ordersExtendCmd = &cobra.Command{
	Use:   "extend <id>",
	Short: "Extend the lifetime of an order (from now, up to the cluster's max)",
	Long: `Moves the expiry of an order with a lifetime later. --by counts from now
(7d, 36h, 2w); --until names the new expiry. Without either the order is
extended by the lifetime it was ordered with, up to its limit.

Whoever may see the order may extend it. An expired order whose teardown
pull request the service opened keeps what it built: the service closes
that pull request again.`,
	Example: `  claims orders extend ord-0123456789ab
  claims orders extend ord-0123456789ab --by 7d
  claims orders extend ord-0123456789ab --until 2027-01-15T18:00:00Z`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		exitOn(runOrdersExtend(os.Stdout, args[0]))
	},
}

func runOrdersExtend(out io.Writer, id string) error {
	if err := checkOutput(); err != nil {
		return err
	}
	req := orders.ExtendRequest{Lifetime: strings.TrimSpace(extendLifetime)}
	if extendUntil != "" {
		if req.Lifetime != "" {
			return fmt.Errorf("--by and --until: give one of them")
		}
		u, err := time.Parse(time.RFC3339, extendUntil)
		if err != nil {
			return fmt.Errorf("--until: %q is no RFC 3339 time (e.g. 2027-01-15T18:00:00Z)", extendUntil)
		}
		req.Until = &u
	}
	svc, err := resolveOrderService()
	if err != nil {
		return err
	}
	o, err := svc.client.Extend(id, req)
	if err != nil {
		return err
	}
	if outputFlag == "json" {
		return writeRaw(out, o.Raw)
	}
	_, _ = fmt.Fprintf(out, "Order %s extended: expires %s.\n", id, expiresText(o))
	if lt := o.Spec.Lifetime; lt != nil && lt.Limit != nil {
		_, _ = fmt.Fprintf(out, "It can be extended until %s at the latest.\n", lt.Limit.UTC().Format(time.RFC3339))
	}
	if o.Phase() == "TeardownPROpen" {
		_, _ = fmt.Fprintln(out, "The service closes its teardown pull request; the order stays.")
	}
	return nil
}

// expiresText is "2026-12-27T10:00:00Z (in 6d)", or "" without an expiry.
// While the order waits for capacity its lifetime does not count.
func expiresText(o *orders.Order) string {
	e := o.ExpiresAt()
	if e == nil {
		if o.LifetimePaused() && !orders.IsFinal(o.Phase()) {
			return "the lifetime starts when there is room"
		}
		return ""
	}
	return e.UTC().Format(time.RFC3339) + " (" + inText(*e) + ")"
}

// expiresShort is the EXPIRES column: "in 6d", "ran out" or "-".
func expiresShort(o *orders.Order) string {
	e := o.ExpiresAt()
	if e == nil || orders.IsFinal(o.Phase()) && o.Phase() != "Ready" {
		return "-"
	}
	return inText(*e)
}

// inText rounds to the nearest unit, so a 7d order reads "in 7d" right
// after the intake, not "in 6d" (#117).
func inText(t time.Time) string {
	d := time.Until(t)
	switch {
	case d <= 0:
		return "ran out"
	case d < time.Hour:
		return fmt.Sprintf("in %dm", max(1, int(d.Round(time.Minute).Minutes())))
	case d < 48*time.Hour:
		return fmt.Sprintf("in %dh", int(d.Round(time.Hour).Hours()))
	}
	return fmt.Sprintf("in %dd", int(d.Round(24*time.Hour).Hours()/24))
}

// durText writes a Go duration as the service sends it (168h0m0s) in days
// where it can: 7d, 1d12h, 36m.
func durText(s string) string {
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return s
	}
	day := 24 * time.Hour
	days, rest := d/day, d%day
	r := ""
	if rest > 0 {
		r = rest.String()
		if strings.HasSuffix(r, "m0s") {
			r = strings.TrimSuffix(r, "0s")
		}
		if strings.HasSuffix(r, "h0m") {
			r = strings.TrimSuffix(r, "0m")
		}
	}
	if days == 0 {
		return r
	}
	return fmt.Sprintf("%dd%s", days, r)
}

// lifetimeRow is the Lifetime row of claims orders get.
func lifetimeRow(o *orders.Order) string {
	lt := o.Spec.Lifetime
	if lt == nil {
		return ""
	}
	s := durText(lt.Requested)
	if lt.Source == "default" {
		s += " (the cluster's default"
	} else {
		s += " (as ordered"
	}
	if lt.Rule != "" {
		s += ", rule " + lt.Rule
	}
	s += ")"
	if lt.Limit != nil {
		s += ", extendable until " + lt.Limit.UTC().Format(time.RFC3339)
	}
	if n := len(lt.Extensions); n > 0 {
		s += fmt.Sprintf(", extended %d time(s)", n)
	}
	return s
}

// policyText is the LIFETIME column of claims clusters.
func policyText(p *orders.LifetimePolicy) string {
	if p == nil || (p.Default == "" && p.Max == "" && len(p.Rules) == 0) {
		return "-"
	}
	parts := []string{}
	if p.Default != "" {
		parts = append(parts, "default "+durText(p.Default))
	}
	if p.Max != "" {
		parts = append(parts, "max "+durText(p.Max))
	}
	if n := len(p.Rules); n > 0 {
		parts = append(parts, fmt.Sprintf("%d rule(s)", n))
	}
	return strings.Join(parts, ", ")
}

func init() {
	addOrderServiceFlags(ordersExtendCmd)
	addOutputFlag(ordersExtendCmd)
	ef := ordersExtendCmd.Flags()
	ef.StringVar(&extendLifetime, "by", "", "New lifetime from now, e.g. 7d, 36h, 2w (default: the lifetime it was ordered with)")
	ef.StringVar(&extendUntil, "until", "", "New expiry, RFC 3339 (e.g. 2027-01-15T18:00:00Z)")
	orderCmd.Flags().StringVar(&orderLifetime, "lifetime", "", "How long the order lives, e.g. 7d or 36h (default: the cluster's default, if any; see claims clusters)")
	ordersCmd.AddCommand(ordersExtendCmd)
}
