package wiring

import (
	"encoding/json"
	"testing"
)

func TestGameKeys(t *testing.T) {
	for _, c := range []struct {
		value string
		errs  int
	}{
		{`{"keys":[]}`, 0},
		{`{"keys":[{"id":"herbal","keys":["KeyH","Mouse3"]},{"id":"cook","keys":[]}]}`, 0},
		{`{"keys":[{"id":"broom","keys":["KeyH"]}]}`, 1},
		{`{"keys":[{"id":"cook","keys":["KeyC"]},{"id":"cook","keys":["KeyH"]}]}`, 1},
		{`{"keys":[{"id":"cook","keys":["KeyC","KeyH","KeyJ"]}]}`, 1},
		{`{"keys":[{"id":"cook","keys":["<b>"]}]}`, 1},
	} {
		var v map[string]any
		if err := json.Unmarshal([]byte(c.value), &v); err != nil {
			t.Fatal(err)
		}
		if errs := checkGameKeys(v); len(errs) != c.errs {
			t.Errorf("%s: %v", c.value, errs)
		}
	}
}
