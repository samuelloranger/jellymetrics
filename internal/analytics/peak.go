package analytics

import (
	"sort"
	"time"
)

// Weekday/hour grid dimensions. Weekday is 1=Monday through 7=Sunday.
const (
	DaysPerWeek = 7
	HoursPerDay = 24
)

// WeekdayNumber converts a Go time into the contract's weekday number.
func WeekdayNumber(t time.Time) int {
	return int(t.Weekday()+6)%DaysPerWeek + 1
}

// PeakCells buckets every play start by local weekday and hour and returns all
// 7x24 cells, zeros included, so the client never has to invent gaps.
func PeakCells(plays []Play, loc *time.Location) []PeakCell {
	if loc == nil {
		loc = time.UTC
	}
	cells := make([]PeakCell, 0, DaysPerWeek*HoursPerDay)
	counts := make(map[int]int, len(plays))
	for _, play := range plays {
		local := play.StartAt.In(loc)
		index := (WeekdayNumber(local)-1)*HoursPerDay + local.Hour()
		counts[index]++
	}
	for weekday := 1; weekday <= DaysPerWeek; weekday++ {
		for hour := 0; hour < HoursPerDay; hour++ {
			cells = append(cells, PeakCell{
				Weekday: weekday,
				Hour:    hour,
				Count:   counts[(weekday-1)*HoursPerDay+hour],
			})
		}
	}
	return cells
}

// PeakOf returns the highest non-zero cell, breaking ties toward the earlier
// weekday and then the earlier hour. All-zero data yields nil.
func PeakOf(cells []PeakCell) *PeakCell {
	cells = append([]PeakCell(nil), cells...)
	sort.Slice(cells, func(i, j int) bool {
		if cells[i].Weekday != cells[j].Weekday {
			return cells[i].Weekday < cells[j].Weekday
		}
		return cells[i].Hour < cells[j].Hour
	})
	var peak *PeakCell
	for i := range cells {
		cell := cells[i]
		if cell.Count <= 0 {
			continue
		}
		if peak == nil || cell.Count > peak.Count {
			peak = &cell
		}
	}
	return peak
}
