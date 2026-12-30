package cmd

// claims status: where an order stands, read from machinery-order-service
// (claims#112). The CLI asks the service; it does not poll pull requests or
// clusters itself.

import (
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/stuttgart-things/claims/internal/orders"
	"github.com/stuttgart-things/claims/internal/templates"
)

var (
	statusAll   bool
	statusWatch bool
)

var statusCmd = &cobra.Command{
	Use:     "status [order-id|name]",
	GroupID: groupClaims,
	Short:   "Where do my orders stand? An overview, or one order by ID or name",
	Long: `Shows where orders stand, as machinery-order-service sees them: pull
request, merge, Flux, the object it built and whether it is ready.

Without an argument: your own orders, as claims orders list shows them;
--all lists every order you may see (yours, your teams', dismissed ones).

An argument starting with ord- is always an order ID: that order. Any
other argument is a name: the order whose name parameter or object (XR)
name is that name, among every order you may see (yours and your teams');
a VM's object is named <name>-vm, so both work. When several orders match
and exactly one of them is not finished (finished: Deleted, Cancelled,
Dismissed, Failed; Ready is not), claims takes that one and says on stderr
how many finished ones it left out. Otherwise several matches (a VM and a
bucket of the same name) are listed with exit 2: pick one by ID. No match
is exit 4.

--watch follows the order like claims orders watch and shows it at the end.

A Ready order with a usage text (how to use what it built, from the
template and the management cluster) shows it under "How to use", as
claims orders get does; -o json has it in status.usage.

Exit codes (a name behaves like a lookup by ID):
  0  order read, any phase (without --watch)
  1  error (5xx, connection); with --watch: the order ends Dismissed,
     Failed or Cancelled, or the timeout
  2  bad flag, or several matching orders (with and without --watch)
  3  401/403 (with and without --watch)
  4  no matching order (with and without --watch)

Claims opened with claims render --create-pr are pull requests, not orders
of the service, and do not show here.`,
	Example: `  claims status
  claims status --all
  claims status ord-0123456789ab
  claims status demo --watch
  claims status demo -o json`,
	Args: cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		timeoutSet = cmd.Flags().Changed("timeout")
		exitOn(runStatus(os.Stdout, args))
	},
}

func runStatus(out io.Writer, args []string) error {
	if err := checkOutput(); err != nil {
		return err
	}
	if len(args) == 0 && statusWatch {
		return usagef("--watch needs an order: claims status <order-id|name> --watch")
	}
	if len(args) == 1 && statusAll {
		return usagef("--all is for the overview (claims status --all); a name is looked up among every order you may see anyway")
	}
	svc, err := resolveOrderService()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		list, err := svc.client.List(orders.ListOptions{Mine: !statusAll, All: statusAll})
		if err != nil {
			return err
		}
		return writeOrderList(out, list)
	}
	id, err := findOrder(svc.client, args[0])
	if err != nil {
		return err
	}
	if statusWatch {
		o, err := watchOrder(out, svc.client, id, "", orderWaitTimeout, watchInterval, outputFlag != "json")
		if err != nil {
			return err
		}
		o = withUsage(svc.client, o)
		if outputFlag == "json" {
			return writeRaw(out, o.Raw)
		}
		_, _ = fmt.Fprintln(out)
		printOrder(out, o)
		return nil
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

// withUsage reads a Ready order once more when it has no usage text yet:
// the service writes it right after the order reaches Ready (claims#157).
// Any error keeps the order as it was.
func withUsage(c *orders.Client, o *orders.Order) *orders.Order {
	if o.Phase() != "Ready" || o.UsageText() != nil {
		return o
	}
	if again, err := c.Get(o.ID()); err == nil && again.Phase() == "Ready" {
		return again
	}
	return o
}

// findOrder turns arg into an order ID: an ID (ord-...) as it is, a name by
// searching every order the caller may see. The service decides what that
// is (machinery-order-service MaySee: the caller's own orders, those whose
// owner is the caller or one of the caller's groups, all for admins);
// all=true keeps the Dismissed ones in the list as well.
func findOrder(c *orders.Client, arg string) (string, error) {
	if strings.HasPrefix(arg, "ord-") {
		return arg, nil
	}
	list, err := c.List(orders.ListOptions{All: true})
	if err != nil {
		return "", err
	}
	var hits []*orders.Order
	for _, o := range list {
		if o.Name() == arg || o.XRName() == arg {
			hits = append(hits, o)
		}
	}
	if len(hits) == 0 {
		return "", &templates.APIError{Status: 404, Message: fmt.Sprintf("no order named %q among the orders you may see (by name parameter or object name; an order ID starts with ord-; list them: claims status --all)", arg)}
	}
	// The same name ordered again after a teardown: the one order still
	// going wins over the finished ones.
	var open []*orders.Order
	for _, o := range hits {
		if !finished(o.Phase()) {
			open = append(open, o)
		}
	}
	if len(open) == 1 {
		if n := len(hits) - 1; n > 0 {
			noun := "orders"
			if n == 1 {
				noun = "order"
			}
			_, _ = fmt.Fprintf(warnOut, "%d more finished %s with this name; give the ID for a specific one (claims status ord-…)\n", n, noun)
		}
		return open[0].ID(), nil
	}
	if len(hits) == 1 {
		return hits[0].ID(), nil
	}
	var b strings.Builder
	tw := tabwriter.NewWriter(&b, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tTEMPLATE\tKIND\tCLUSTER\tPHASE\tAGE")
	for _, o := range hits {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", o.ID(), o.Spec.Template, firstNonEmpty(o.XRKind(), "-"),
			o.Spec.Placement.ManagementCluster, o.Phase(), age(o.Metadata.CreationTimestamp))
	}
	_ = tw.Flush()
	return "", usagef("%d orders match %q; pick one by ID (claims status <id>):\n%s", len(hits), arg, strings.TrimRight(b.String(), "\n"))
}

// finished reports whether an order with this phase is over: nothing of it
// is left or coming (Ready is not finished: its object exists).
func finished(phase string) bool {
	switch phase {
	case "Deleted", "Cancelled", "Dismissed", "Failed":
		return true
	}
	return false
}

func init() {
	addOrderServiceFlags(statusCmd)
	addOutputFlag(statusCmd)
	f := statusCmd.Flags()
	f.BoolVar(&orderNonInter, "non-interactive", false, "Never ask (claims status never asks; accepted for scripts)")
	f.BoolVar(&statusAll, "all", false, "Overview of every order you may see, not only yours")
	f.BoolVarP(&statusWatch, "watch", "w", false, "Follow the order until Ready (or Failed, Cancelled, Dismissed, Deleted)")
	f.DurationVar(&orderWaitTimeout, "timeout", 60*time.Minute, "How long --watch waits")
	f.DurationVar(&watchInterval, "interval", 10*time.Second, "Poll interval of --watch")
	rootCmd.AddCommand(statusCmd)
}
