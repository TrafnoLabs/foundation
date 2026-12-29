package personal

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/records/data"
)

func TestFilesOf(t *testing.T) {
	got := filesOf(data.Record{
		"_id": json.RawMessage(`"5"`), "one": json.RawMessage(`{"id":"a","name":"a.pdf","size":3,"contentType":"application/pdf"}`),
		"many": json.RawMessage(`[{"id":"b","name":"b.png","size":3,"contentType":"image/png"}]`), "link": json.RawMessage(`"c"`), "none": json.RawMessage(`null`),
	})
	slices.Sort(got)
	if !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("the files are %q", got)
	}
}
