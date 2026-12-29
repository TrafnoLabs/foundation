package figures

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Units a figure may be said in.
const (
	Count   = "count"
	Rate    = "rate"    // a second
	Seconds = "seconds" // how long
	Bytes   = "bytes"
	ByteSec = "bytesRate"
	Share   = "share" // 0 to 1
	Dollars = "usd"
)

// Say is a figure in words a person reads: 1.4 GB, 320 ms, 12%.
func Say(v float64, unit string) string {
	if v < 0 {
		return "-" + Say(-v, unit)
	}
	switch unit {
	case Seconds:
		return sayTime(v)
	case Bytes:
		return sayBytes(v)
	case ByteSec:
		return sayBytes(v) + "/s"
	case Share:
		p := v * 100
		if p > 0 && p < 10 {
			return trim(p, 1) + "%"
		}
		return trim(p, 0) + "%"
	case Dollars:
		if v > 0 && v < 0.01 {
			return "<$0.01"
		}
		return "$" + group(strconv.FormatFloat(v, 'f', 2, 64))
	case Rate:
		return sayCount(v) + "/s"
	}
	return sayCount(v)
}

func trim(v float64, digits int) string {
	s := strconv.FormatFloat(v, 'f', digits, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	if s == "-0" {
		s = "0"
	}
	return s
}

func group(s string) string {
	whole, rest, _ := strings.Cut(s, ".")
	sign := ""
	if strings.HasPrefix(whole, "-") {
		sign, whole = "-", whole[1:]
	}
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	if rest != "" {
		rest = "." + rest
	}
	return sign + whole + rest
}

func sayCount(v float64) string {
	switch a := math.Abs(v); {
	case a >= 1e9:
		return trim(v/1e9, 1) + "B"
	case a >= 1e6:
		return trim(v/1e6, 1) + "M"
	case a >= 1e4:
		return trim(v/1e3, 1) + "K"
	case a >= 100 || a == math.Trunc(a):
		return group(trim(v, 0))
	case a >= 0.095:
		return trim(v, 1)
	case a > 0:
		return "<0.1"
	}
	return "0"
}

func sayBytes(v float64) string {
	for _, u := range []struct {
		of   float64
		name string
	}{{1 << 40, "TB"}, {1 << 30, "GB"}, {1 << 20, "MB"}, {1 << 10, "KB"}} {
		if n := v / u.of; math.Abs(n) >= 1 {
			if math.Abs(n) >= 100 {
				return trim(n, 0) + " " + u.name
			}
			return trim(n, 1) + " " + u.name
		}
	}
	return trim(v, 0) + " B"
}

func sayTime(v float64) string {
	switch {
	case v <= 0:
		return "0 ms"
	case v < 0.0001:
		return "<0.1 ms"
	case v < 0.01:
		return trim(v*1000, 1) + " ms"
	case v < 1:
		return trim(v*1000, 0) + " ms"
	case v < 10:
		return trim(v, 1) + " s"
	case v < 120:
		return trim(v, 0) + " s"
	}
	return Lasted(time.Duration(v * float64(time.Second)))
}

// Lasted is a length of time in its one or two largest units: 3 minutes,
// 2 hours, 40 days.
func Lasted(d time.Duration) string {
	for _, u := range []struct {
		of   time.Duration
		name string
	}{{24 * time.Hour, "day"}, {time.Hour, "hour"}, {time.Minute, "minute"}} {
		if n := int(math.Round(d.Hours() / u.of.Hours())); d >= u.of {
			if n == 1 {
				return "1 " + u.name
			}
			return fmt.Sprintf("%d %ss", n, u.name)
		}
	}
	return "under a minute"
}
