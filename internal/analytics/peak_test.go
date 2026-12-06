package analytics

import (
	"testing"
	"time"
)

func TestWeekdayNumber(t *testing.T) {
	// 2026-12-06 is a Sunday.
	sunday := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	if got := WeekdayNumber(sunday); got != 7 {
		t.Fatalf("Sunday = %d, want 7", got)
	}
	for offset, want := range []int{1, 2, 3, 4, 5, 6} {
		day := sunday.AddDate(0, 0, offset+1) // Monday..Saturday
		if got := WeekdayNumber(day); got != want {
			t.Fatalf("%v = %d, want %d", day.Weekday(), got, want)
		}
	}
}

func TestPeakCellsReturnsFullGridAndUsesLocalTime(t *testing.T) {
	toronto, err := time.LoadLocation("America/Toronto")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}
	// 2026-12-01 02:00 UTC is 2026-11-30 21:00 EST: Monday, hour 21.
	plays := []Play{
		{StartAt: time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC)},
		{StartAt: time.Date(2026, 12, 1, 2, 30, 0, 0, time.UTC)},
	}

	cells := PeakCells(plays, toronto)
	if len(cells) != DaysPerWeek*HoursPerDay {
		t.Fatalf("cells = %d, want %d", len(cells), DaysPerWeek*HoursPerDay)
	}
	index := (1-1)*HoursPerDay + 21
	if cells[index].Weekday != 1 || cells[index].Hour != 21 || cells[index].Count != 2 {
		t.Fatalf("target cell = %#v", cells[index])
	}

	total := 0
	for _, cell := range cells {
		total += cell.Count
	}
	if total != len(plays) {
		t.Fatalf("total plays = %d, want %d", total, len(plays))
	}

	// The same instant buckets differently in UTC.
	if got := PeakCells(plays, time.UTC); got[1*HoursPerDay+2].Count != 2 {
		t.Fatalf("UTC cell = %#v", got[1*HoursPerDay+2])
	}
}

func TestPeakOf(t *testing.T) {
	if peak := PeakOf(PeakCells(nil, time.UTC)); peak != nil {
		t.Fatalf("all-zero peak = %#v, want nil", peak)
	}

	cells := PeakCells(nil, time.UTC)
	for i := range cells {
		cells[i].Count = 0
	}
	cells[(2-1)*HoursPerDay+5].Count = 3
	cells[(1-1)*HoursPerDay+9].Count = 3
	cells[(3-1)*HoursPerDay+1].Count = 2

	peak := PeakOf(cells)
	if peak == nil || peak.Weekday != 1 || peak.Hour != 9 || peak.Count != 3 {
		t.Fatalf("peak = %#v, want Monday 09:00 x3", peak)
	}

	// Unsorted input still resolves the earliest tie.
	shuffled := []PeakCell{
		{Weekday: 1, Hour: 9, Count: 3},
		{Weekday: 2, Hour: 5, Count: 3},
	}
	if got := PeakOf(shuffled); got == nil || got.Weekday != 1 || got.Hour != 9 {
		t.Fatalf("shuffled peak = %#v", got)
	}
}
