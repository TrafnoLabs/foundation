package records

import (
	"encoding/json"
	"fmt"

	"github.com/SgtFlame/foundation/backend/features/text/sheet"
)

// MaxSheetBytes is the largest workbook a sheet field holds: a save is an
// event, and an event is one message.
const MaxSheetBytes = 4 << 20

// checkSheet checks a workbook's shape; its values and formulas are kept
// as the browser wrote them.
func checkSheet(v any) (any, error) {
	if _, ok := v.(map[string]any); !ok {
		return nil, want("a workbook {format: 1, sheets: []}", v)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxSheetBytes {
		return nil, fmt.Errorf("the spreadsheet is %d KB, more than the %d KB a record may hold", len(raw)>>10, MaxSheetBytes>>10)
	}
	if _, err := sheet.Parse(raw); err != nil {
		return nil, err
	}
	return v, nil
}

// SheetText is what a workbook says, as a table for each sheet: what
// search finds and a formula field reads.
func SheetText(raw json.RawMessage) string {
	book, err := sheet.Parse(raw)
	if err != nil {
		return ""
	}
	text, _ := book.Markdown()
	return text
}
