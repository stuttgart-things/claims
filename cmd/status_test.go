package cmd

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// statusOrder is an order as GET /orders and GET /orders/{id} send it.
func statusOrder(id, template, name, kind, xrName, phase string) map[string]any {
	status := map[string]any{"phase": phase}
	if kind != "" {
		status["xrRef"] = map[string]any{"kind": kind, "name": xrName}
	}
	return map[string]any{
		"metadata": map[string]any{"name": id, "creationTimestamp": "2026-01-02T03:04:05Z"},
		"spec": map[string]any{"template": template, "parameters": map[string]any{"name": name},
			"placement": map[string]any{"managementCluster": "mc-a"}},
		"status": status,
	}
}

// setupStatusTest serves: alpha (a Ready VM with everything filled in), a
// VM and a bucket both named beta, and gamma (Failed).
func setupStatusTest(t *testing.T) *fakeOrderService {
	t.Helper()
	f := setupOrderTest(t)
	alpha := statusOrder("ord-alpha", "vm", "alpha", "NativeVM", "alpha-vm", "Ready")
	st := alpha["status"].(map[string]any)
	st["delivery"] = map[string]any{"pullRequest": map[string]any{"number": 5, "url": "https://example.com/pr/5"},
		"mergeSHA": "0123456789abcdef0123456789abcdef01234567"}
	st["flux"] = map[string]any{"lastAppliedRevision": "main@sha1:0123456789abcdef", "appliedAt": "2026-01-02T04:00:00Z"}
	st["live"] = map[string]any{"found": true, "ready": true, "statusMessage": "Available", "address": "192.0.2.20",
		"info": map[string]any{"os": "x"}, "lastSeenAt": "2026-01-02T05:00:00Z"}
	// Fields claims does not know, and values its struct would reshape:
	// -o json must still print them as the service sent them.
	alpha["extra"] = map[string]any{"z": 1, "a": "<b>&</b>"}
	alpha["spec"].(map[string]any)["parameters"].(map[string]any)["count"] = 3.5
	f.listItems = []map[string]any{
		alpha,
		statusOrder("ord-beta-vm", "vm", "beta", "NativeVM", "beta-vm", "Building"),
		statusOrder("ord-beta-bucket", "bucket", "beta", "Bucket", "beta", "Ready"),
		statusOrder("ord-gamma", "vm", "gamma", "", "", "Failed"),
	}
	return f
}

func TestStatusByID(t *testing.T) {
	f := setupStatusTest(t)
	var out bytes.Buffer
	if err := runStatus(&out, []string{"ord-alpha"}); err != nil {
		t.Fatal(err)
	}
	if len(f.listQueries) != 0 {
		t.Errorf("an ID is read directly, not searched: %v", f.listQueries)
	}
	for _, want := range []string{"Order:", "ord-alpha", "Pull request:", "https://example.com/pr/5",
		"Merged:", "0123456", "Flux:", "main@sha1:0123456789abcdef", "XR:", "NativeVM/alpha-vm",
		"Live:", "ready – Available", "Address:", "192.0.2.20"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("misses %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "0123456789abcdef01234567") {
		t.Errorf("merge SHA not shortened:\n%s", out.String())
	}
}

func TestStatusByName(t *testing.T) {
	for name, arg := range map[string]string{"parameters.name": "alpha", "xrRef.name": "alpha-vm"} {
		t.Run(name, func(t *testing.T) {
			f := setupStatusTest(t)
			var out bytes.Buffer
			if err := runStatus(&out, []string{arg}); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out.String(), "ord-alpha") || !strings.Contains(out.String(), "NativeVM/alpha-vm") {
				t.Errorf("out:\n%s", out.String())
			}
			// The search covers every order the caller may see, not only
			// the caller's own: no mine, all=true.
			if len(f.listQueries) != 1 || f.listQueries[0] != "all=true" {
				t.Errorf("queries %v, want [all=true]", f.listQueries)
			}
		})
	}
}

func TestStatusAmbiguous(t *testing.T) {
	setupStatusTest(t)
	var out bytes.Buffer
	err := runStatus(&out, []string{"beta"})
	if got := exitOf(err); got != exitCodeUsage {
		t.Fatalf("exit %d, want %d (err %v)", got, exitCodeUsage, err)
	}
	for _, want := range []string{"2 orders match \"beta\"", "ID", "TEMPLATE", "KIND", "CLUSTER",
		"ord-beta-vm", "ord-beta-bucket", "bucket", "NativeVM", "Bucket", "mc-a"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error misses %q:\n%s", want, err)
		}
	}
	if out.Len() != 0 {
		t.Errorf("stdout: %q", out.String())
	}
}

func TestStatusNotFound(t *testing.T) {
	setupStatusTest(t)
	for _, arg := range []string{"nope", "ord-nope"} {
		err := runStatus(&bytes.Buffer{}, []string{arg})
		if got := exitOf(err); got != exitCodeNotFound {
			t.Errorf("%s: exit %d, want %d (err %v)", arg, got, exitCodeNotFound, err)
		}
	}
}

func TestStatusDenied(t *testing.T) {
	f := setupStatusTest(t)
	f.listStatus = 403
	for _, args := range [][]string{{"alpha"}, nil} {
		err := runStatus(&bytes.Buffer{}, args)
		if got := exitOf(err); got != exitCodeDenied {
			t.Errorf("%v: exit %d, want %d (err %v)", args, got, exitCodeDenied, err)
		}
	}
}

func TestStatusOverview(t *testing.T) {
	f := setupStatusTest(t)
	var out bytes.Buffer
	if err := runStatus(&out, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "ID  ") || !strings.Contains(out.String(), "ord-beta-bucket") {
		t.Errorf("overview:\n%s", out.String())
	}
	statusAll = true
	if err := runStatus(&bytes.Buffer{}, nil); err != nil {
		t.Fatal(err)
	}
	if want := []string{"mine=true", "all=true"}; len(f.listQueries) != 2 || f.listQueries[0] != want[0] || f.listQueries[1] != want[1] {
		t.Errorf("queries %v, want %v", f.listQueries, want)
	}
	// The same table as claims orders list.
	statusAll = false
	var list bytes.Buffer
	ordersMine = true
	t.Cleanup(func() { ordersMine = false })
	if err := runOrdersList(&list); err != nil {
		t.Fatal(err)
	}
	if list.String() != out.String() {
		t.Errorf("claims status:\n%s\nclaims orders list --mine:\n%s", out.String(), list.String())
	}
}

func TestStatusFlags(t *testing.T) {
	setupStatusTest(t)
	statusWatch = true
	if err := runStatus(&bytes.Buffer{}, nil); exitOf(err) != exitCodeUsage {
		t.Errorf("--watch without an order: %v", err)
	}
	statusWatch, statusAll = false, true
	if err := runStatus(&bytes.Buffer{}, []string{"alpha"}); exitOf(err) != exitCodeUsage {
		t.Errorf("--all with a name: %v", err)
	}
}

func TestStatusWatch(t *testing.T) {
	setupStatusTest(t)
	statusWatch = true

	// ord-1 goes Ordered, PROpen, Ready: exit 0, the order shown at the end.
	var out bytes.Buffer
	if err := runStatus(&out, []string{"ord-1"}); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	for _, want := range []string{"PROpen", "address 192.0.2.10", "Phase:", "Ready"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("watch misses %q:\n%s", want, out.String())
		}
	}

	// gamma (by name) is Failed: exit 1.
	err := runStatus(&bytes.Buffer{}, []string{"gamma"})
	if got := exitOf(err); got != exitCodeError || !strings.Contains(err.Error(), "ended Failed") {
		t.Errorf("Failed: exit %d (err %v)", got, err)
	}
}

// -o json prints the service's object as it sent it (indented), not the
// part claims decodes: fields claims does not know stay, nothing is added,
// and every command prints the same bytes for the same order.
func TestStatusJSONIsTheServiceBody(t *testing.T) {
	f := setupStatusTest(t)
	outputFlag = "json"
	body, err := json.Marshal(f.listItems[0])
	if err != nil {
		t.Fatal(err)
	}
	var want bytes.Buffer
	if err := json.Indent(&want, body, "", "  "); err != nil {
		t.Fatal(err)
	}
	want.WriteString("\n")

	for name, run := range map[string]func(*bytes.Buffer) error{
		"orders get":    func(b *bytes.Buffer) error { return runOrdersGet(b, "ord-alpha") },
		"orders watch":  func(b *bytes.Buffer) error { return runOrdersWatch(b, "ord-alpha") },
		"status <id>":   func(b *bytes.Buffer) error { return runStatus(b, []string{"ord-alpha"}) },
		"status <name>": func(b *bytes.Buffer) error { return runStatus(b, []string{"alpha-vm"}) },
		"status --watch": func(b *bytes.Buffer) error {
			statusWatch = true
			defer func() { statusWatch = false }()
			return runStatus(b, []string{"alpha"})
		},
		"orders list [0]": func(b *bytes.Buffer) error {
			return firstOfList(b, func(o *bytes.Buffer) error { return runOrdersList(o) })
		},
		"status --all [0]": func(b *bytes.Buffer) error {
			statusAll = true
			defer func() { statusAll = false }()
			return firstOfList(b, func(o *bytes.Buffer) error { return runStatus(o, nil) })
		},
	} {
		var out bytes.Buffer
		if err := run(&out); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if out.String() != want.String() {
			t.Errorf("%s -o json:\n%s\nwant the service's body:\n%s", name, out.String(), want.String())
		}
	}
}

// firstOfList runs a list command with -o json and writes its first item
// the way writeRaw writes one order.
func firstOfList(b *bytes.Buffer, run func(*bytes.Buffer) error) error {
	var list bytes.Buffer
	if err := run(&list); err != nil {
		return err
	}
	var items []json.RawMessage
	if err := json.Unmarshal(list.Bytes(), &items); err != nil {
		return err
	}
	var compact, item bytes.Buffer
	if err := json.Compact(&compact, items[0]); err != nil {
		return err
	}
	if err := json.Indent(&item, compact.Bytes(), "", "  "); err != nil {
		return err
	}
	b.Write(item.Bytes())
	b.WriteString("\n")
	return nil
}
