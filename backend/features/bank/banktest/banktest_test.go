package banktest_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/bank"
	"github.com/SgtFlame/foundation/backend/features/bank/banktest"
	"github.com/SgtFlame/foundation/backend/features/bank/contracttest"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
)

func open(t *testing.T, s *banktest.Server) (call, ctl contracttest.Caller) {
	t.Helper()
	ctx := adapter.Context{Context: context.Background(), Args: features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{TenantID: 1}}}
	conn := adapter.Connection{ID: "c1", Type: banktest.TypeID, Tenant: 1, Settings: json.RawMessage(`{"key":"k"}`)}
	page, session, err := s.Impl().Link.Start(ctx, conn, "https://axiom.test/back", "p")
	if err != nil || page != "https://axiom.test/back" {
		t.Fatal(page, err)
	}
	token, name, err := s.Impl().Link.Finish(ctx, conn, session)
	if err != nil || name != "First Test Bank" {
		t.Fatal(name, err)
	}
	conn.Settings = json.RawMessage(`{"key":"k","accessToken":"` + token + `"}`)
	sess, err := s.Impl().Open(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	mk := func(contract string) contracttest.Caller {
		return func(op string, args any) (json.RawMessage, error) {
			raw, _ := json.Marshal(args)
			c := ctx
			c.Contract, c.Operation = contract, op
			return sess.Call(c, op, raw)
		}
	}
	return mk(bank.ContractRef), mk(banktest.ControlRef)
}

func TestContractSuite(t *testing.T) {
	call, ctl := open(t, banktest.New())
	do := func(op string, args map[string]any) string {
		raw, err := ctl(op, args)
		if err != nil {
			t.Fatal(op, err)
		}
		var out struct{ ID string }
		_ = json.Unmarshal(raw, &out)
		return out.ID
	}
	for range 2 * banktest.PageSize { // several pages
		do("post", map[string]any{"amount": "-1", "description": "SMALL THING"})
	}
	contracttest.CheckType(t, banktest.Type())
	contracttest.Run(t, call, contracttest.World{
		Spend: func(amount, description string, pending bool) string {
			return do("post", map[string]any{"amount": "-" + amount, "description": description, "pending": pending})
		},
		Settle:    func(id, amount string) { do("settle", map[string]any{"id": id, "amount": "-" + amount}) },
		Change:    func(id, amount string) { do("change", map[string]any{"id": id, "amount": "-" + amount}) },
		Drop:      func(id string) { do("drop", map[string]any{"id": id}) },
		SignedOut: func(on bool) { do("signOut", map[string]any{"on": on}) },
	})
	do("forget", nil)
	if _, err := call("transactions.sync", map[string]any{"cursor": "0.e.1.0"}); contracttest.Code(err) != connectors.CodeInvalid {
		t.Fatal(err)
	}
}

func TestMetadata(t *testing.T) {
	contracts := map[string]connectors.Contract{bank.ContractRef: bank.Contract(), banktest.ControlRef: banktest.ControlContract()}
	for ref, c := range contracts {
		if p := connectors.CheckContract(c); len(p) > 0 {
			t.Error(ref, p)
		}
	}
	if p := connectors.CheckType(banktest.Type(), func(ref string) (connectors.Contract, bool) { c, ok := contracts[ref]; return c, ok }); len(p) > 0 {
		t.Error(p)
	}
}
