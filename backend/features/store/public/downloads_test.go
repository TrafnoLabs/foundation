package storepublic

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestByteRange(t *testing.T) {
	for _, c := range []struct {
		name, spec, ifRange string
		from, to            int64
		part                bool
	}{
		{"all", "", "", 0, 99, false},
		{"goes on", "bytes=40-", "", 40, 99, true},
		{"goes on with the same file", "bytes=40-", `"f1"`, 40, 99, true},
		{"the file was replaced", "bytes=40-", `"f0"`, 0, 99, false},
		{"a piece", "bytes=10-19", "", 10, 19, true},
		{"past the end is cut", "bytes=10-1000", "", 10, 99, true},
		{"the last ten", "bytes=-10", "", 90, 99, true},
		{"more than there is, from the end", "bytes=-1000", "", 0, 99, true},
		{"two pieces", "bytes=0-1,5-6", "", 0, 99, false},
		{"backwards", "bytes=20-10", "", 0, 99, false},
		{"nonsense", "bytes=x-y", "", 0, 99, false},
		{"starts past the end, for the caller to refuse", "bytes=100-", "", 100, 99, true},
	} {
		h := http.Header{}
		if c.spec != "" {
			h.Set("Range", c.spec)
		}
		if c.ifRange != "" {
			h.Set("If-Range", c.ifRange)
		}
		if from, to, part := byteRange(h, `"f1"`, 100); from != c.from || to != c.to || part != c.part {
			t.Errorf("%s: %d-%d %v", c.name, from, to, part)
		}
	}
	h := http.Header{}
	h.Set("Range", "bytes=0-")
	if from, to, part := byteRange(h, `"f1"`, 0); from != 0 || to != -1 || part {
		t.Errorf("an empty file: %d-%d %v", from, to, part)
	}
}

func TestOver(t *testing.T) {
	line := orderLine{Quantity: 2}
	lost := order{Payment: "paid", Lines: []orderLine{line}}
	if err := json.Unmarshal([]byte(`{"dispute": {"status": "lost"}}`), &lost); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		o    order
		over bool
	}{
		"paid":           {order{Payment: "paid", Lines: []orderLine{line}}, false},
		"not paid":       {order{Payment: "open", Lines: []orderLine{line}}, true},
		"refunded":       {order{Payment: "refunded", Lines: []orderLine{line}}, true},
		"one of two":     {order{Payment: "partRefunded", Lines: []orderLine{{Quantity: 2, Back: 1}}}, false},
		"both back":      {order{Payment: "partRefunded", Lines: []orderLine{{Quantity: 2, Back: 2}}}, true},
		"no such line":   {order{Payment: "paid"}, true},
		"a lost dispute": {lost, true},
	} {
		if got := c.o.over(0); got != c.over {
			t.Errorf("%s: %v", name, got)
		}
	}
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if !(link{Until: "2027-01-01T00:00:00Z"}).ended(now) || (link{Until: "2027-01-01T00:00:01Z"}).ended(now) {
		t.Error("the last moment of a link")
	}
}
