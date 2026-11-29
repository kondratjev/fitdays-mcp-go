package fitdays

import (
	"encoding/json"
	"strings"
	"time"
)

// ParseTime accepts unix seconds (number or string), RFC3339 and YYYY-MM-DD.
func ParseTime(v any) (time.Time, bool) {
	switch x := v.(type) {
	case time.Time:
		if x.IsZero() {
			return time.Time{}, false
		}
		return x.UTC(), true
	case json.Number:
		return parseTimeString(x.String())
	case string:
		return parseTimeString(x)
	}
	if n, ok := Number(v); ok && n > 0 {
		return unixTime(n), true
	}
	return time.Time{}, false
}

func parseTimeString(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), true
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.UTC(), true
	}
	if n, ok := Number(s); ok && n > 0 {
		return unixTime(n), true
	}
	return time.Time{}, false
}

func unixTime(n float64) time.Time {
	sec := int64(n)
	if n > 1e12 {
		sec = int64(n / 1000)
	}
	return time.Unix(sec, 0).UTC()
}
