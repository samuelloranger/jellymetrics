package analytics

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the distroless image has no zoneinfo; LoadLocation must work
)

// ErrInvalidRange is returned for a range outside 7d/30d/90d.
var ErrInvalidRange = errors.New("invalid range")

// ErrInvalidCursor is returned for a cursor this service did not issue.
var ErrInvalidCursor = errors.New("invalid cursor")

// ErrInvalidWindow is returned when an explicit from/to pair is malformed.
var ErrInvalidWindow = errors.New("invalid time window")

// Range is one supported reporting range.
type Range string

const (
	Range7d  Range = "7d"
	Range30d Range = "30d"
	Range90d Range = "90d"

	// DefaultRange is what the API uses when the query parameter is absent.
	DefaultRange = Range7d
)

// ParseRange validates a range query value. An empty value selects the default.
func ParseRange(raw string) (Range, error) {
	switch strings.TrimSpace(raw) {
	case "":
		return DefaultRange, nil
	case string(Range7d):
		return Range7d, nil
	case string(Range30d):
		return Range30d, nil
	case string(Range90d):
		return Range90d, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrInvalidRange, raw)
	}
}

// Days returns the range length in whole days.
func (r Range) Days() int {
	switch r {
	case Range90d:
		return 90
	case Range30d:
		return 30
	default:
		return 7
	}
}

// Window is a UTC half-open interval [From, To).
type Window struct {
	From time.Time
	To   time.Time
}

// Window evaluates the range at now, in UTC.
func (r Range) Window(now time.Time) Window {
	to := now.UTC()
	return Window{From: to.AddDate(0, 0, -r.Days()), To: to}
}

// DefaultActivityWindow is the window /activity uses when no bounds are given.
const DefaultActivityWindow = 30 * 24 * time.Hour

// ResolveActivityWindow applies the default window and validates the pair.
func ResolveActivityWindow(from, to, now time.Time) (Window, error) {
	now = now.UTC()
	switch {
	case from.IsZero() && to.IsZero():
		from = now.Add(-DefaultActivityWindow)
		to = now
	case to.IsZero():
		to = now
	case from.IsZero():
		from = to.Add(-DefaultActivityWindow)
	}
	from, to = from.UTC(), to.UTC()
	if !from.Before(to) {
		return Window{}, fmt.Errorf("%w: from must be before to", ErrInvalidWindow)
	}
	return Window{From: from, To: to}, nil
}

// cursorVersion keeps an obviously foreign cursor from being read as an offset.
const cursorVersion = "v1"

// EncodeCursor renders an opaque offset cursor.
func EncodeCursor(offset int) string {
	if offset < 0 {
		offset = 0
	}
	return base64.RawURLEncoding.EncodeToString([]byte(cursorVersion + ":" + strconv.Itoa(offset)))
}

// DecodeCursor reads a cursor issued by EncodeCursor. An empty cursor is zero.
func DecodeCursor(raw string) (int, error) {
	if strings.TrimSpace(raw) == "" {
		return 0, nil
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return 0, fmt.Errorf("%w: %q", ErrInvalidCursor, raw)
	}
	version, value, ok := strings.Cut(string(decoded), ":")
	if !ok || version != cursorVersion {
		return 0, fmt.Errorf("%w: %q", ErrInvalidCursor, raw)
	}
	offset, err := strconv.Atoi(value)
	if err != nil || offset < 0 {
		return 0, fmt.Errorf("%w: %q", ErrInvalidCursor, raw)
	}
	return offset, nil
}

// PageSize is the default page for cursor-paginated routes.
func PageSize(limit int) int {
	if limit <= 0 {
		return 50
	}
	if limit > 200 {
		return 200
	}
	return limit
}
