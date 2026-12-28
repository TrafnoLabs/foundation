package budgetsheet

import "testing"

func TestAModelIsGivenOnlyAnOpenBudget(t *testing.T) {
	shut := map[string]any{"columns": []any{map[string]any{"id": "name", "name": "Name"}}, "rows": []any{}, "ai": false}
	if d, err := ForModel(shut); err == nil || d != nil {
		t.Errorf("a budget closed to AI gave %+v", d)
	}
	shut["ai"] = true
	if d, err := ForModel(shut); err != nil || len(d.Columns) != 1 {
		t.Errorf("%+v %v", d, err)
	}
	if d, err := ForModel(nil); err != nil || d != nil {
		t.Errorf("none gave %+v %v", d, err)
	}
}
