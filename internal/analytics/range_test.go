package analytics

import (
	"errors"
	"testing"
	"time"
)

func TestParseRange(t *testing.T) {
	for raw, want := range map[string]Range{
		"":     Range7d,
		"7d":   Range7d,
		"30d":  Range30d,
		"90d":  Range90d,
		" 30d": Range30d,
	} {
		got, err := ParseRange(raw)
		if err != nil {
			t.Fatalf("ParseRange(%q): %v", raw, err)
		}
		if got != want {
			t.Fatalf("ParseRange(%q) = %q, want %q", raw, got, want)
		}
	}
	for _, raw := range []string{"1d", "365d", "week", "7"} {
		if _, err := ParseRange(raw); !errors.Is(err, ErrInvalidRange) {
			t.Fatalf("ParseRange(%q) error = %v, want ErrInvalidRange", raw, err)
		}
	}
}

func TestRangeWindowIsUTCHalfOpen(t *testing.T) {
	now := time.Date(2026, 12, 6, 23, 30, 0, 0, time.FixedZone("EST", -5*3600))
	window := Range30d.Window(now)
	if window.To.Location() != time.UTC || window.From.Location() != time.UTC {
		t.Fatal("window bounds are not UTC")
	}
	if !window.To.Equal(now.UTC()) {
		t.Fatalf("to = %v, want %v", window.To, now.UTC())
	}
	if want := now.UTC().AddDate(0, 0, -30); !window.From.Equal(want) {
		t.Fatalf("from = %v, want %v", window.From, want)
	}
	if !window.From.Before(window.To) {
		t.Fatal("window is not half-open")
	}
}

func TestRangeWindowCrossesDSTWithoutShiftingClock(t *testing.T) {
	// 2026-03-08 is the US spring-forward; the range math is UTC, so a 7d window
	// is exactly 168 hours regardless of the local zone.
	now := time.Date(2026, 3, 9, 4, 0, 0, 0, time.UTC)
	window := Range7d.Window(now)
	if got := window.To.Sub(window.From); got != 7*24*time.Hour {
		t.Fatalf("window length = %v, want 168h", got)
	}
}

func TestResolveActivityWindow(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

	window, err := ResolveActivityWindow(time.Time{}, time.Time{}, now)
	if err != nil {
		t.Fatalf("default window: %v", err)
	}
	if !window.To.Equal(now) || window.To.Sub(window.From) != DefaultActivityWindow {
		t.Fatalf("default window = %+v", window)
	}

	from := now.Add(-time.Hour)
	window, err = ResolveActivityWindow(from, time.Time{}, now)
	if err != nil {
		t.Fatalf("from only: %v", err)
	}
	if !window.From.Equal(from) || !window.To.Equal(now) {
		t.Fatalf("from-only window = %+v", window)
	}

	to := now.Add(-time.Hour)
	window, err = ResolveActivityWindow(time.Time{}, to, now)
	if err != nil {
		t.Fatalf("to only: %v", err)
	}
	if !window.To.Equal(to) || window.To.Sub(window.From) != DefaultActivityWindow {
		t.Fatalf("to-only window = %+v", window)
	}

	if _, err := ResolveActivityWindow(now, now, now); !errors.Is(err, ErrInvalidWindow) {
		t.Fatalf("equal bounds error = %v, want ErrInvalidWindow", err)
	}
	if _, err := ResolveActivityWindow(now, now.Add(-time.Hour), now); !errors.Is(err, ErrInvalidWindow) {
		t.Fatalf("reversed bounds error = %v, want ErrInvalidWindow", err)
	}
}

func TestCursorRoundTrip(t *testing.T) {
	if got, err := DecodeCursor(""); err != nil || got != 0 {
		t.Fatalf("empty cursor = (%d, %v)", got, err)
	}
	for _, offset := range []int{0, 1, 50, 12345} {
		raw := EncodeCursor(offset)
		got, err := DecodeCursor(raw)
		if err != nil || got != offset {
			t.Fatalf("DecodeCursor(%q) = (%d, %v), want %d", raw, got, err, offset)
		}
	}
	if raw := EncodeCursor(-4); raw != EncodeCursor(0) {
		t.Fatalf("negative offset cursor = %q, want %q", raw, EncodeCursor(0))
	}
	for _, raw := range []string{"not-base64!", "djI6LTE", "djE6eA", "djI6MQ"} {
		if _, err := DecodeCursor(raw); !errors.Is(err, ErrInvalidCursor) {
			t.Fatalf("DecodeCursor(%q) error = %v, want ErrInvalidCursor", raw, err)
		}
	}
}

func TestActivityCursorRoundTrip(t *testing.T) {
	if cursor, err := DecodeActivityCursor(""); err != nil || cursor != nil {
		t.Fatalf("empty cursor = (%v, %v), want (nil, nil)", cursor, err)
	}
	for _, want := range []ActivityCursor{
		{OccurredAt: time.Date(2026, 12, 6, 15, 4, 5, 123456789, time.UTC), ID: "live:session-1|item-1"},
		{OccurredAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), ID: ""},
	} {
		raw := EncodeActivityCursor(want.OccurredAt, want.ID)
		got, err := DecodeActivityCursor(raw)
		if err != nil {
			t.Fatalf("DecodeActivityCursor(%q): %v", raw, err)
		}
		if !got.OccurredAt.Equal(want.OccurredAt) || got.ID != want.ID {
			t.Fatalf("cursor = %+v, want %+v", *got, want)
		}
	}
	for _, raw := range []string{"not-base64!", EncodeCursor(3), "djE6YToxOng"} {
		if _, err := DecodeActivityCursor(raw); !errors.Is(err, ErrInvalidCursor) {
			t.Fatalf("DecodeActivityCursor(%q) error = %v, want ErrInvalidCursor", raw, err)
		}
	}
}

func TestPageSize(t *testing.T) {
	for limit, want := range map[int]int{-1: 50, 0: 50, 1: 1, 50: 50, 200: 200, 500: 200} {
		if got := PageSize(limit); got != want {
			t.Fatalf("PageSize(%d) = %d, want %d", limit, got, want)
		}
	}
	if got := PageSizeOrDefault(0); got != 50 {
		t.Fatalf("PageSizeOrDefault(0) = %d, want 50", got)
	}
}
