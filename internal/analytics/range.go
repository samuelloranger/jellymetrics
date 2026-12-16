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

// ErrInvalidRange is returned for a range outside 7d/30d/90d/12m/all.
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
	Range12m Range = "12m"
	RangeAll Range = "all"

	// RangeCustom is the label echoed for an explicit from/to window. It is
	// never a valid ?range= value; custom windows arrive as from/to instead.
	RangeCustom Range = "custom"

	// DefaultRange is what the API uses when the query parameter is absent.
	DefaultRange = Range7d
)

// Epoch is the floor for an all-time window when no older bound is known.
var Epoch = time.Unix(0, 0).UTC()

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
	case string(Range12m):
		return Range12m, nil
	case string(RangeAll):
		return RangeAll, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrInvalidRange, raw)
	}
}

// Days returns the range length in whole days. 12m is calendar-based (see
// Window) and all has no fixed length; both report an approximate day count
// here only for callers that need a rough figure.
func (r Range) Days() int {
	switch r {
	case Range12m:
		return 365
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

// Window evaluates the range at now, in UTC. The all range starts at Epoch;
// ResolveRangeWindow replaces that bound with the oldest known history when
// the caller has one.
func (r Range) Window(now time.Time) Window {
	to := now.UTC()
	switch r {
	case Range12m:
		return Window{From: to.AddDate(0, -12, 0), To: to}
	case RangeAll:
		return Window{From: Epoch, To: to}
	default:
		return Window{From: to.AddDate(0, 0, -r.Days()), To: to}
	}
}

// RangeRequest selects a report window: either a preset range or an explicit
// from/to pair of RFC3339 timestamps. When either bound is set the pair wins
// over the preset and both bounds are required.
type RangeRequest struct {
	Range string
	From  string
	To    string
}

// ValidateRangeRequest checks a request without needing `now` or persisted
// state, so callers can reject malformed input before loading context (a
// storage failure must never mask a client error as a 500).
func ValidateRangeRequest(req RangeRequest) error {
	if req.From != "" || req.To != "" {
		_, _, err := ResolveRangeWindow(req, Epoch, time.Time{})
		return err
	}
	_, err := ParseRange(req.Range)
	return err
}

// ResolveRangeWindow evaluates a RangeRequest at now. floor, when non-zero,
// is the oldest bound an all-time window may claim (oldest imported entry or
// tracking start); a zero floor leaves all-time starting at Epoch. The
// returned label is the preset name, or "custom" for an explicit pair.
func ResolveRangeWindow(req RangeRequest, now, floor time.Time) (Window, string, error) {
	now = now.UTC()
	if req.From != "" || req.To != "" {
		if req.From == "" || req.To == "" {
			return Window{}, "", fmt.Errorf("%w: from and to must be given together", ErrInvalidWindow)
		}
		from, err := time.Parse(time.RFC3339, req.From)
		if err != nil {
			return Window{}, "", fmt.Errorf("%w: from must be an RFC3339 timestamp", ErrInvalidWindow)
		}
		to, err := time.Parse(time.RFC3339, req.To)
		if err != nil {
			return Window{}, "", fmt.Errorf("%w: to must be an RFC3339 timestamp", ErrInvalidWindow)
		}
		window := Window{From: from.UTC(), To: to.UTC()}
		if !window.From.Before(window.To) {
			return Window{}, "", fmt.Errorf("%w: from must be before to", ErrInvalidWindow)
		}
		return window, string(RangeCustom), nil
	}
	rng, err := ParseRange(req.Range)
	if err != nil {
		return Window{}, "", err
	}
	window := rng.Window(now)
	if rng == RangeAll && !floor.IsZero() {
		window.From = floor.UTC()
	}
	return window, string(rng), nil
}

// Previous returns the equal-length window immediately before this one, for
// period-over-period deltas. An all-time window (starting at Epoch) has no
// previous period and reports false.
func (w Window) Previous() (Window, bool) {
	if w.From.Equal(Epoch) || !w.From.Before(w.To) {
		return Window{}, false
	}
	duration := w.To.Sub(w.From)
	return Window{From: w.From.Add(-duration), To: w.From}, true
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

// ActivityCursor pins an activity page to the last returned row instead of a
// list offset. Rows are ordered by (occurred_at DESC, source_entry_key DESC),
// so a play inserted between requests cannot shift a page and make the next
// one repeat or skip an entry.
type ActivityCursor struct {
	OccurredAt time.Time
	ID         string
}

// EncodeActivityCursor renders an opaque keyset cursor for the given row.
func EncodeActivityCursor(occurredAt time.Time, id string) string {
	payload := cursorVersion + ":a:" +
		strconv.FormatInt(occurredAt.UTC().UnixNano(), 10) + ":" +
		base64.RawURLEncoding.EncodeToString([]byte(id))
	return base64.RawURLEncoding.EncodeToString([]byte(payload))
}

// DecodeActivityCursor reads a cursor issued by EncodeActivityCursor. An empty
// cursor reports a nil cursor, meaning "start from the newest row".
func DecodeActivityCursor(raw string) (*ActivityCursor, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %q", ErrInvalidCursor, raw)
	}
	parts := strings.SplitN(string(decoded), ":", 4)
	if len(parts) != 4 || parts[0] != cursorVersion || parts[1] != "a" {
		return nil, fmt.Errorf("%w: %q", ErrInvalidCursor, raw)
	}
	nanos, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil {
		return nil, fmt.Errorf("%w: %q", ErrInvalidCursor, raw)
	}
	id, err := base64.RawURLEncoding.DecodeString(parts[3])
	if err != nil {
		return nil, fmt.Errorf("%w: %q", ErrInvalidCursor, raw)
	}
	return &ActivityCursor{
		OccurredAt: time.Unix(0, nanos).UTC(),
		ID:         string(id),
	}, nil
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
