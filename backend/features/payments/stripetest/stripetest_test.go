package stripetest_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/payments"
	"github.com/SgtFlame/foundation/backend/features/payments/contracttest"
	"github.com/SgtFlame/foundation/backend/features/payments/stripetest"
)

func ctx(contract string) adapter.Context {
	return adapter.Context{Context: context.Background(), Contract: contract, Args: features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{TenantID: 1}}}
}

func TestMetadata(t *testing.T) {
	if ps := connectors.CheckContract(stripetest.ControlContract()); len(ps) > 0 {
		t.Fatal(ps)
	}
}

func TestContractSuite(t *testing.T) {
	srv := stripetest.New()
	srv.Poll = time.Millisecond
	sess, err := srv.Impl().Open(ctx(payments.ContractRef), adapter.Connection{ID: "c1", Type: stripetest.TypeID, Tenant: 1, Settings: json.RawMessage(`{"account":"ledgerly","embeds":true,"live":true}`)})
	if err != nil {
		t.Fatal(err)
	}
	call := func(contract string) contracttest.Caller {
		return func(op string, args any) (json.RawMessage, error) {
			raw, _ := json.Marshal(args)
			return sess.Call(ctx(contract), op, raw)
		}
	}
	control := func(op, field string) func(string) error {
		return func(id string) error {
			_, err := call(stripetest.ControlRef)(op, map[string]string{field: id})
			return err
		}
	}
	// Events through the watched source, as a connection's would come.
	watch, stop := context.WithCancel(context.Background())
	defer stop()
	got := make(chan string, 1000)
	go func() {
		c := ctx(payments.ContractRef)
		c.Context = watch
		_ = sess.(adapter.Watcher).Watch(c, nil, func(e adapter.Event) error { got <- e.Name; return nil })
	}()
	time.Sleep(20 * time.Millisecond) // the source starts at the newest event
	var names []string
	events := func() ([]string, error) {
		time.Sleep(20 * time.Millisecond)
		for {
			select {
			case n := <-got:
				names = append(names, n)
			default:
				return names, nil
			}
		}
	}
	contracttest.Run(t, call(payments.ContractRef), contracttest.Options{
		PayAs: func(id string, typed map[string]string) error {
			args := map[string]any{"session": id}
			for k, v := range typed {
				args[k] = v
			}
			_, err := call(stripetest.ControlRef)("pay", args)
			return err
		},
		Pay: control("pay", "session"), FailPayment: control("failPayment", "session"), Renew: control("renew", "subscription"), Events: events,
	})

	ctl := call(stripetest.ControlRef)
	if _, err := ctl("fail", map[string]any{"operation": "check", "kind": "rateLimited"}); err != nil {
		t.Fatal(err)
	}
	if _, err := call(payments.ContractRef)("check", map[string]any{}); contracttest.Code(err) != connectors.CodeRateLimited {
		t.Fatalf("a failed call: %v", err)
	}
	raw, err := ctl("state", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	var st struct {
		Events  []string       `json:"events"`
		Objects map[string]int `json:"objects"`
	}
	_ = json.Unmarshal(raw, &st)
	if st.Objects["customer"] == 0 || len(st.Events) == 0 {
		t.Fatalf("state: %s", raw)
	}
	if _, err := ctl("pay", map[string]any{"session": "cs_missing"}); contracttest.Code(err) != connectors.CodeInvalid {
		t.Fatalf("paying a missing session: %v", err)
	}
}

// A refund that fails and a dispute move the balance and tell of it
// (forge 74b-2).
func TestRefundsAndDisputes(t *testing.T) {
	srv := stripetest.New()
	srv.Poll = time.Millisecond
	sess, err := srv.Impl().Open(ctx(payments.ContractRef), adapter.Connection{ID: "c1", Type: stripetest.TypeID, Tenant: 1, Settings: json.RawMessage(`{"account":"moneyback"}`)})
	if err != nil {
		t.Fatal(err)
	}
	do := func(contract, op string, args map[string]any, into any) {
		t.Helper()
		raw, _ := json.Marshal(args)
		out, err := sess.Call(ctx(contract), op, raw)
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		if into != nil {
			if err := json.Unmarshal(out, into); err != nil {
				t.Fatal(err)
			}
		}
	}
	watch, stop := context.WithCancel(context.Background())
	defer stop()
	got := make(chan adapter.Event, 100)
	go func() {
		c := ctx(payments.ContractRef)
		c.Context = watch
		_ = sess.(adapter.Watcher).Watch(c, nil, func(e adapter.Event) error { got <- e; return nil })
	}()
	time.Sleep(20 * time.Millisecond)
	heard := func(name string, into any) {
		t.Helper()
		for {
			select {
			case e := <-got:
				if e.Name != name {
					continue
				}
				raw, _ := json.Marshal(e.Payload)
				var n struct{ Object json.RawMessage }
				if err := json.Unmarshal(raw, &n); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(n.Object, into); err != nil {
					t.Fatal(err)
				}
				return
			case <-time.After(5 * time.Second):
				t.Fatalf("no %s came", name)
			}
		}
	}
	balance := func(want int64) {
		t.Helper()
		var st struct{ Balance int64 }
		do(stripetest.ControlRef, "state", map[string]any{}, &st)
		if st.Balance != want {
			t.Fatalf("the balance is %d, not %d", st.Balance, want)
		}
	}
	var made payments.Session
	do(payments.ContractRef, "checkout.create", map[string]any{"key": "k1", "mode": "payment", "successUrl": "https://example.test/ok", "cancelUrl": "https://example.test/no",
		"lines": []any{map[string]any{"name": "Mug", "unitAmount": 10000, "currency": "usd", "quantity": 1}}}, &made)
	do(stripetest.ControlRef, "pay", map[string]any{"session": made.ID}, nil)
	do(payments.ContractRef, "checkout.get", map[string]any{"id": made.ID}, &made)
	const net = 10000 - 320
	balance(net)

	var r, heardR payments.Refund
	do(payments.ContractRef, "refund.create", map[string]any{"key": "r1", "paymentIntent": made.PaymentIntent, "amount": 2500}, &r)
	if heard("refundCreated", &heardR); heardR.ID != r.ID || heardR.PaymentIntent != made.PaymentIntent || heardR.Amount != 2500 {
		t.Fatalf("the refund heard of: %+v", heardR)
	}
	balance(net - 2500)
	do(stripetest.ControlRef, "failRefund", map[string]any{"refund": r.ID}, nil)
	if heard("refundFailed", &heardR); heardR.Status != "failed" {
		t.Fatalf("the refund that failed: %+v", heardR)
	}
	balance(net)

	var d payments.Dispute
	do(stripetest.ControlRef, "dispute", map[string]any{"payment": made.PaymentIntent}, nil)
	if heard("disputeOpened", &d); d.Status != "needsResponse" || d.PaymentIntent != made.PaymentIntent || d.Reason != "productNotReceived" || d.DueBy == "" {
		t.Fatalf("the dispute: %+v", d)
	}
	balance(net - 10000 - 1500)
	do(stripetest.ControlRef, "closeDispute", map[string]any{"dispute": d.ID, "won": true}, nil)
	if heard("disputeClosed", &d); d.Status != "won" {
		t.Fatalf("the dispute decided: %+v", d)
	}
	balance(net - 1500)
}
