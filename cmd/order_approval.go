package cmd

// claims orders pending / approve / reject (claims#152): the approval of
// an order in PROpen, decided by machinery-order-service (ADR 0007,
// machinery-order-service#65). claims only passes the decision on; who
// may approve, and whether the order still can be, is the service's
// answer. Same scope as Backstage's approvals page (sthings-backstage#328).
// In TeardownPROpen the same calls decide the order's teardown
// (machinery-order-service#101): approving merges the delete-claim pull
// request, which deletes the resource. In ChangePROpen they decide the
// order's change (machinery-order-service#67): approving merges the
// change-claim pull request.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"

	"github.com/stuttgart-things/claims/internal/orders"
	"github.com/stuttgart-things/claims/internal/templates"
)

// maxDecisionText is the service's limit for a comment or reason.
const maxDecisionText = 500

var (
	approveComment string
	rejectReason   string
)

var ordersPendingCmd = &cobra.Command{
	Use:   "pending",
	Short: "List the orders, teardowns and changes you may approve now (PROpen, TeardownPROpen, ChangePROpen)",
	Long: `Lists the orders waiting in PROpen, and the teardowns waiting in
TeardownPROpen, that you may approve now: the service applies the approval
rules of each order's management cluster (claims clusters) and leaves out
your own orders where self-approval is not allowed. For a teardown the PR
column is its delete-claim pull request; approving it deletes the resource.
For a change (ChangePROpen) it is its change-claim pull request.`,
	Example: `  claims orders pending
  claims orders pending -o json`,
	Args: cobra.NoArgs,
	Run: func(cmd *cobra.Command, args []string) {
		exitOn(runOrdersPending(os.Stdout))
	},
}

func runOrdersPending(out io.Writer) error {
	if err := checkOutput(); err != nil {
		return err
	}
	svc, err := resolveOrderService()
	if err != nil {
		return err
	}
	list, err := svc.client.List(orders.ListOptions{Approvable: true})
	if err != nil {
		return err
	}
	if outputFlag != "json" && len(list) == 0 {
		_, _ = fmt.Fprintln(out, "Nothing to approve.")
		return nil
	}
	if err := writeOrderList(out, list); err != nil {
		return err
	}
	if outputFlag != "json" {
		_, _ = fmt.Fprintln(out, "\nDecide: claims orders approve <id> [--comment ...] | claims orders reject <id> --reason ...")
	}
	return nil
}

var ordersApproveCmd = &cobra.Command{
	Use:   "approve <id>",
	Short: "Approve an order in PROpen (or its teardown or change): the service merges the pull request once its checks pass",
	Long: `Approves an order waiting in PROpen. The service records you as the
approver (from your token), comments on the pull request and merges it once
its checks pass. In TeardownPROpen it approves the teardown: the service
merges the delete-claim pull request and the resource is deleted. In
ChangePROpen it approves the change: the service merges the change-claim
pull request and Flux applies it.

Interactively the order is shown first and the approval is sent for the
order as shown: if it changed in the meantime the service refuses (409).
You cannot approve an order you may not (403): your own order where the
cluster forbids self-approval, or no approval rule of the cluster names you.`,
	Example: `  claims orders pending
  claims orders approve ord-0123456789ab --comment "size ok"`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		exitOn(runOrdersApprove(os.Stdout, args[0]))
	},
}

func runOrdersApprove(out io.Writer, id string) error {
	if err := checkOutput(); err != nil {
		return err
	}
	comment := strings.TrimSpace(approveComment)
	if len(comment) > maxDecisionText {
		return usagef("--comment: at most %d characters", maxDecisionText)
	}
	svc, err := resolveOrderService()
	if err != nil {
		return err
	}
	req := orders.ApproveRequest{Comment: comment}
	if interactiveMode() {
		o, err := svc.client.Get(id)
		if err != nil {
			return decisionError("approve", id, err)
		}
		printOrder(out, o)
		title, desc := "Approve order "+id+"?", "The service merges the pull request once its checks pass."
		if isTeardownDecision(o) {
			title = "Approve the teardown of order " + id + "?"
			desc = "The service merges the delete-claim pull request once its checks pass: this DELETES the resource."
		}
		if isChangeDecision(o) {
			title = "Approve the change of order " + id + "?"
			desc = "The service merges the change-claim pull request once its checks pass; Flux then applies it (a VM may restart)."
		}
		ok := false
		if err := huh.NewConfirm().Title(title).Description(desc).
			Affirmative("Approve").Negative("Not now").Value(&ok).Run(); err != nil {
			return err
		}
		if !ok {
			return errAborted
		}
		req.ResourceVersion = o.Metadata.ResourceVersion
	}
	o, err := svc.client.Approve(id, req)
	if err != nil {
		return decisionError("approve", id, err)
	}
	if outputFlag == "json" {
		return writeRaw(out, o.Raw)
	}
	if isChangeDecision(o) {
		_, _ = fmt.Fprintf(out, "Approved the change of %s; the service merges %s once its checks pass.\n",
			id, firstNonEmpty(o.ChangePRURL(), "the change-claim pull request"))
	} else if isTeardownDecision(o) {
		_, _ = fmt.Fprintf(out, "Approved the teardown of %s; the service merges %s once its checks pass, then the resource is deleted.\n",
			id, firstNonEmpty(o.TeardownPRURL(), "the delete-claim pull request"))
	} else {
		_, _ = fmt.Fprintf(out, "Approved %s; the service merges %s once its checks pass.\n", id, firstNonEmpty(o.PRURL(), "the pull request"))
	}
	_, _ = fmt.Fprintf(out, "Follow it: claims orders watch %s\n", id)
	return nil
}

var ordersRejectCmd = &cobra.Command{
	Use:   "reject <id>",
	Short: "Reject an order in PROpen (or its teardown or change): the service closes the pull request",
	Long: `Rejects an order waiting in PROpen. --reason is required: the orderer
reads it in the order's history and on the pull request. The service closes
the pull request and the order ends Cancelled. In TeardownPROpen it rejects
the teardown: the delete-claim pull request is closed and the order stays.
In ChangePROpen it rejects the change: the change-claim pull request is
closed and the order stays as it was.

The orderer may reject their own order (a cancel with a reason); anybody
else needs an approval rule of the cluster that names them (403 otherwise).`,
	Example: `  claims orders reject ord-0123456789ab --reason "use the small size, large needs a budget"`,
	Args:    cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		exitOn(runOrdersReject(os.Stdout, args[0]))
	},
}

func runOrdersReject(out io.Writer, id string) error {
	if err := checkOutput(); err != nil {
		return err
	}
	reason := strings.TrimSpace(rejectReason)
	if len(reason) > maxDecisionText {
		return usagef("--reason: at most %d characters", maxDecisionText)
	}
	svc, err := resolveOrderService()
	if err != nil {
		return err
	}
	req := orders.RejectRequest{Reason: reason}
	if interactiveMode() {
		o, err := svc.client.Get(id)
		if err != nil {
			return decisionError("reject", id, err)
		}
		printOrder(out, o)
		if req.Reason == "" {
			if err := huh.NewText().Title("Why do you reject it?").
				Description("The orderer reads it.").CharLimit(maxDecisionText).
				Validate(func(s string) error {
					if strings.TrimSpace(s) == "" {
						return errors.New("a reason is required")
					}
					return nil
				}).Value(&req.Reason).Run(); err != nil {
				return err
			}
			req.Reason = strings.TrimSpace(req.Reason)
		}
		title, desc := "Reject order "+id+"?", "The service closes the pull request; the order ends Cancelled."
		if isTeardownDecision(o) {
			title = "Reject the teardown of order " + id + "?"
			desc = "The service closes the delete-claim pull request; the order and its resource stay."
		}
		if isChangeDecision(o) {
			title = "Reject the change of order " + id + "?"
			desc = "The service closes the change-claim pull request; the order stays as it was."
		}
		ok := false
		if err := huh.NewConfirm().Title(title).Description(desc).
			Affirmative("Reject").Negative("Not now").Value(&ok).Run(); err != nil {
			return err
		}
		if !ok {
			return errAborted
		}
		req.ResourceVersion = o.Metadata.ResourceVersion
	}
	if req.Reason == "" {
		return usagef("--reason is required: the orderer reads it")
	}
	o, err := svc.client.Reject(id, req)
	if err != nil {
		return decisionError("reject", id, err)
	}
	if outputFlag == "json" {
		return writeRaw(out, o.Raw)
	}
	if isChangeDecision(o) {
		_, _ = fmt.Fprintf(out, "Rejected the change of %s; the service closes %s and the order stays as it was.\n",
			id, firstNonEmpty(o.ChangePRURL(), "the change-claim pull request"))
		return nil
	}
	if isTeardownDecision(o) {
		_, _ = fmt.Fprintf(out, "Rejected the teardown of %s; the service closes %s and the order stays.\n",
			id, firstNonEmpty(o.TeardownPRURL(), "the delete-claim pull request"))
		return nil
	}
	_, _ = fmt.Fprintf(out, "Rejected %s; the service closes the pull request and the order ends Cancelled.\n", id)
	return nil
}

// isChangeDecision reports whether a decision on o is about its change
// (machinery-order-service#67): its change-claim pull request is open.
// The answer of a reject may already be back in Ready: then the change
// still names the decision.
func isChangeDecision(o *orders.Order) bool {
	return o.Phase() == "ChangePROpen" || (o.Spec.Change != nil && o.Spec.Change.Decision != nil && o.Status.Change != nil &&
		o.Status.Change.Attempt == o.Spec.Change.Attempt && o.Status.Change.Outcome == "")
}

// isTeardownDecision reports whether a decision on o is about its teardown
// (machinery-order-service#101): its delete-claim pull request is open.
func isTeardownDecision(o *orders.Order) bool {
	return o.Phase() == "TeardownPROpen"
}

// approvalError is a refusal of approve/reject in the service's words. It
// unwraps to the APIError, so the exit code stays the documented one (403:
// 3, 404: 4).
type approvalError struct {
	msg string
	ae  *templates.APIError
}

func (e *approvalError) Error() string { return e.msg }
func (e *approvalError) Unwrap() error { return e.ae }

// decisionError says why the service refused verb on order id. A 403 of
// the order service is about the approval rules, so the hint of
// templates.ServiceStatusError is dropped and the service's own message
// shown; 409 says the order moved on.
func decisionError(verb, id string, err error) error {
	var ae *templates.APIError
	if !errors.As(err, &ae) {
		return err
	}
	msg := ae.Message
	switch ae.Status {
	case 403:
		return &approvalError{fmt.Sprintf("you may not %s order %s: %s", verb, id, msg), ae}
	case 404:
		return &approvalError{fmt.Sprintf("order %s not found (or not visible to you)", id), ae}
	case 409:
		return &approvalError{fmt.Sprintf("order %s cannot be %s now: %s (claims orders get %s shows where it is)", id, pastTense(verb), msg, id), ae}
	}
	return err
}

func pastTense(verb string) string {
	if verb == "approve" {
		return "approved"
	}
	return "rejected"
}

func init() {
	for _, c := range []*cobra.Command{ordersPendingCmd, ordersApproveCmd, ordersRejectCmd} {
		addOrderServiceFlags(c)
		addOutputFlag(c)
		c.Flags().BoolVar(&orderNonInter, "non-interactive", false, "Never ask (default without a terminal)")
	}
	ordersApproveCmd.Flags().StringVar(&approveComment, "comment", "", "Comment for the history and the pull request (optional)")
	ordersRejectCmd.Flags().StringVar(&rejectReason, "reason", "", "Why (required): the orderer reads it")
	ordersCmd.AddCommand(ordersPendingCmd, ordersApproveCmd, ordersRejectCmd)
}
