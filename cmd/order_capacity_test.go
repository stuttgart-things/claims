package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stuttgart-things/claims/internal/orders"
)

// waitingOrder is an order in the queue of a capacity pool, as the service
// sends it.
func waitingOrder(id string) map[string]any {
	since := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	return map[string]any{
		"metadata": map[string]any{"name": id, "creationTimestamp": since},
		"spec": map[string]any{
			"template": "micro-vm", "parameters": map[string]any{"name": "pool-3"},
			"placement": map[string]any{"managementCluster": "mc-a"},
			"lifetime":  map[string]any{"requested": "48h0m0s", "source": "default", "expiresAt": time.Now().Add(47 * time.Hour).UTC().Format(time.RFC3339)},
		},
		"status": map[string]any{
			"phase": "WaitingForCapacity", "message": "waiting for capacity in pool kata: memory 8Gi (2Gi free); position 2",
			"capacity": map[string]any{
				"pool": "kata", "demand": map[string]any{"memory": "8Gi", "disk": "40Gi"}, "position": 2,
				"waitingSince": since, "deadline": time.Now().Add(23 * time.Hour).UTC().Format(time.RFC3339),
			},
		},
	}
}

func TestWaitingOrderShown(t *testing.T) {
	f := setupOrderTest(t)
	f.listItems = []map[string]any{waitingOrder("ord-w")}

	var out bytes.Buffer
	if err := runOrdersGet(&out, "ord-w"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"pool kata, takes disk 40Gi, memory 8Gi; position 2; waits until ", "(in 23h), then it is cancelled",
		"the lifetime starts when there is room", "memory 8Gi (2Gi free)",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("get lacks %q:\n%s", want, out.String())
		}
	}

	out.Reset()
	if err := runOrdersList(&out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || !strings.HasPrefix(strings.Join(strings.Fields(lines[0]), " "), "ID NAME TEMPLATE CLUSTER PHASE") {
		t.Fatalf("list:\n%s", out.String())
	}
	// ID, name, template, cluster, phase, age, and no expiry yet.
	if got := strings.Fields(lines[1]); len(got) < 7 || got[1] != "pool-3" || got[4] != "WaitingForCapacity" || got[6] != "-" {
		t.Errorf("row %q", lines[1])
	}
}

func TestBeforeMerge(t *testing.T) {
	if !orders.BeforeMerge(orders.WaitingForCapacity) || orders.BeforeMerge("Merged") || orders.BeforeMerge("Cancelled") {
		t.Error("BeforeMerge")
	}
}

func TestLifetimePaused(t *testing.T) {
	at := func(h int) *time.Time { v := time.Date(2026, 12, 30, h, 0, 0, 0, time.UTC); return &v }
	for name, c := range map[string]struct {
		phase    string
		capacity *orders.Capacity
		started  *time.Time
		want     bool
	}{
		"no pool":              {"Ready", nil, nil, false},
		"waits":                {"WaitingForCapacity", &orders.Capacity{WaitingSince: at(1)}, nil, true},
		"fitted at once":       {"PROpen", &orders.Capacity{AdmittedAt: at(1)}, nil, false},
		"admitted, not begun":  {"Placed", &orders.Capacity{WaitingSince: at(1), AdmittedAt: at(3)}, nil, true},
		"admitted and started": {"PROpen", &orders.Capacity{WaitingSince: at(1), AdmittedAt: at(3)}, at(3), false},
	} {
		o := &orders.Order{}
		o.Status.Phase, o.Status.Capacity = c.phase, c.capacity
		o.Spec.Lifetime = &orders.Lifetime{ExpiresAt: *at(9), StartedAt: c.started}
		if got := o.LifetimePaused(); got != c.want || (o.ExpiresAt() == nil) != c.want {
			t.Errorf("%s: paused %v, expires %v", name, got, o.ExpiresAt())
		}
	}
}

// The wait for capacity is left out of the default timeout, but not of one
// the user gave.
func TestWatchWaitingTimeout(t *testing.T) {
	setupOrderTest(t)
	var gets atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		o := waitingOrder("ord-w")
		if gets.Add(1) > 40 { // 40 polls of 5ms, longer than the timeout
			o["status"] = map[string]any{"phase": "Ready"}
		}
		_ = json.NewEncoder(w).Encode(o)
	}))
	t.Cleanup(srv.Close)
	t.Setenv(EnvOrdersURL, srv.URL)
	svc, err := resolveOrderService()
	if err != nil {
		t.Fatal(err)
	}
	watch := func() (*orders.Order, error) {
		gets.Store(0)
		return watchOrder(&bytes.Buffer{}, svc.client, "ord-w", "", 100*time.Millisecond, 5*time.Millisecond, false)
	}
	if o, err := watch(); err != nil || o.Phase() != "Ready" {
		t.Errorf("default timeout: %v", err)
	}
	timeoutSet = true
	if _, err := watch(); err == nil || !strings.Contains(err.Error(), "still WaitingForCapacity") {
		t.Errorf("--timeout: %v", err)
	}
}
