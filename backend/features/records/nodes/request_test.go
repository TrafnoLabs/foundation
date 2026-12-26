package recordsnodes

import (
	"testing"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	cognitionnodes "github.com/SgtFlame/foundation/backend/features/cognition/nodes"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// A query put together with fromPairs keeps its filter: dropping it would
// read every record (forge 7r-3).
func TestRequestFromPairs(t *testing.T) {
	v, err := cognitionnodes.Eval(`fromPairs([["filter", {field: "_id", op: "in", value: ["-"]}], ["limit", 5]])`, nil)
	if err != nil {
		t.Fatal(err)
	}
	q, err := request[data.Query](&cognition.Exec{Node: cognition.Node{}}, cognition.Values{"query": v}, "query")
	if err != nil || q.Filter == nil || q.Filter.Field != "_id" || q.Limit != 5 {
		t.Fatalf("the query is %+v, %v", q, err)
	}
	if _, err := request[data.Query](&cognition.Exec{Node: cognition.Node{}}, cognition.Values{"query": "crmContact"}, "query"); err == nil {
		t.Error("a query that is no object was dropped")
	}
}
