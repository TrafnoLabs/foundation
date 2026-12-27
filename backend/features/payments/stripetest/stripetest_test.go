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
	sess, err := srv.Impl().Open(ctx(payments.ContractRef), adapter.Connection{ID: "c1", Type: stripetest.TypeID, Tenant: 1, Settings: json.RawMessage(`{"account":"ledgerly"}`)})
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
