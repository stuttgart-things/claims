package cmd

import (
	"fmt"
	"io"
	"os"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"

	"github.com/stuttgart-things/claims/internal/orders"
)

// claims orders dismiss (claims#159, with the dismiss_order MCP tool): close
// a Failed or Cancelled order of which nothing is left. The service checks
// that itself and names what is left (409).

var dismissReason string

var ordersDismissCmd = &cobra.Command{
	Use:   "dismiss <id>",
	Short: "Close a Failed or Cancelled order of which nothing is left",
	Long: `Asks machinery-order-service to close a Failed or Cancelled order: it ends
Dismissed and leaves the default lists (claims orders list shows it with
--phase Dismissed). The service first checks that nothing of the order is
left: files on the base branch, its branches, open pull requests, the
resource on the management cluster. If something is, it refuses and names it.`,
	Example: `  claims orders dismiss ord-0123456789ab --reason "test order"`,
	Args:    cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		exitOn(runOrdersDismiss(os.Stdout, args[0]))
	},
}

func runOrdersDismiss(out io.Writer, id string) error {
	if err := checkOutput(); err != nil {
		return err
	}
	svc, err := resolveOrderService()
	if err != nil {
		return err
	}
	if interactiveMode() {
		ok := false
		if err := huh.NewConfirm().Title("Dismiss order " + id + "?").
			Description("It ends Dismissed and is hidden from the order lists.").
			Affirmative("Dismiss it").Negative("Keep it").Value(&ok).Run(); err != nil {
			return err
		}
		if !ok {
			return errAborted
		}
	}
	o, err := svc.client.Dismiss(id, orders.DismissRequest{Reason: dismissReason})
	if err != nil {
		return err
	}
	if outputFlag == "json" {
		return writeRaw(out, o.Raw)
	}
	_, _ = fmt.Fprintf(out, "Order %s is %s.\n", id, o.Phase())
	return nil
}

func init() {
	addOrderServiceFlags(ordersDismissCmd)
	addOutputFlag(ordersDismissCmd)
	ordersDismissCmd.Flags().BoolVar(&orderNonInter, "non-interactive", false, "Never ask (default without a terminal)")
	ordersDismissCmd.Flags().StringVar(&dismissReason, "reason", "", "Why, kept in the order's history")
	ordersCmd.AddCommand(ordersDismissCmd)
}
