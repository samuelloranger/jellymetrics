package quality

import (
	"strings"
	"testing"
)

func TestEvaluateRules(t *testing.T) {
	tests := []struct {
		name string
		item Media
		want []string
	}{
		{
			name: "1920x960 letterboxed is not flagged",
			item: Media{ItemID: "a", ItemName: "A", Width: 1920, Height: 960},
			want: nil,
		},
		{
			name: "720x576 DVD width is flagged",
			item: Media{ItemID: "b", ItemName: "B", Width: 720, Height: 576},
			want: []string{RuleSDWidth},
		},
		{
			name: "1280x720 with low bitrate is flagged",
			item: Media{ItemID: "c", ItemName: "C", Width: 1280, Height: 720, Bitrate: 800_000},
			want: []string{RuleLowBitrate},
		},
		{
			name: "missing metadata is never flagged",
			item: Media{ItemID: "d", ItemName: "D", Height: 576},
			want: nil,
		},
		{
			name: "unknown bitrate is never flagged",
			item: Media{ItemID: "e", ItemName: "E", Width: 1920, Height: 1080},
			want: nil,
		},
		{
			name: "bitrate at the floor is accepted",
			item: Media{ItemID: "f", ItemName: "F", Width: 1280, Height: 720, Bitrate: LowBitrateFloor},
			want: nil,
		},
		{
			name: "width just above the SD ceiling is accepted",
			item: Media{ItemID: "g", ItemName: "G", Width: SDWidthMaxWidth + 1, Height: 576},
			want: nil,
		},
		{
			name: "low bitrate below 1280 width is not the rule",
			item: Media{ItemID: "h", ItemName: "H", Width: 1024, Height: 576, Bitrate: 500_000},
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			findings := Evaluate(tc.item)
			got := make([]string, 0, len(findings))
			for _, finding := range findings {
				got = append(got, finding.RuleID)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("rule ids = %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("rule ids = %v, want %v", got, tc.want)
				}
			}
		})
	}
}

func TestFindingShapeAndStableID(t *testing.T) {
	item := Media{
		ItemID: "item-1", ItemName: "Movie", ItemType: "Movie",
		Width: 720, Height: 480, Bitrate: 500_000, Codec: "h264", Container: "mkv",
	}
	findings := Evaluate(item)
	if len(findings) != 1 {
		t.Fatalf("findings = %d, want 1", len(findings))
	}
	finding := findings[0]

	wantID := item.ItemID + ":" + RuleSDWidth + ":" + RuleVersionV1
	if finding.ID != wantID {
		t.Fatalf("id = %q, want %q", finding.ID, wantID)
	}
	if finding.RuleVersion != RuleVersionV1 || finding.Confidence != ConfidenceHigh || finding.Score != 90 {
		t.Fatalf("finding = %#v", finding)
	}
	if finding.Reason == "" || !strings.Contains(finding.Reason, "720px") {
		t.Fatalf("reason = %q", finding.Reason)
	}
	if finding.Facts.Width == nil || *finding.Facts.Width != 720 {
		t.Fatalf("facts width = %v", finding.Facts.Width)
	}
	if finding.Facts.Bitrate == nil || *finding.Facts.Bitrate != 500_000 {
		t.Fatalf("facts bitrate = %v", finding.Facts.Bitrate)
	}
	if finding.Facts.Codec != "h264" || finding.Facts.Container != "mkv" {
		t.Fatalf("facts = %#v", finding.Facts)
	}

	// Recomputing the same facts yields the same id.
	again := Evaluate(item)
	if len(again) != 1 || again[0].ID != finding.ID {
		t.Fatalf("id changed on recompute: %#v", again)
	}
}

func TestFactsOmitUnknownValues(t *testing.T) {
	findings := Evaluate(Media{ItemID: "x", ItemName: "X", Width: 640})
	if len(findings) != 1 {
		t.Fatalf("findings = %d, want 1", len(findings))
	}
	facts := findings[0].Facts
	if facts.Height != nil || facts.Bitrate != nil {
		t.Fatalf("unknown facts leaked: %#v", facts)
	}
}

func TestSortOrdersByScoreThenNameThenID(t *testing.T) {
	findings := []Finding{
		{ID: "3", ItemID: "c", ItemName: "Same", Score: 60},
		{ID: "2", ItemID: "b", ItemName: "Zed", Score: 90},
		{ID: "1", ItemID: "a", ItemName: "Same", Score: 90},
		{ID: "4", ItemID: "d", ItemName: "Alpha", Score: 90},
	}
	Sort(findings)
	got := []string{findings[0].ID, findings[1].ID, findings[2].ID, findings[3].ID}
	want := []string{"4", "1", "2", "3"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}
}
