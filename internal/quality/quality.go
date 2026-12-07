// Package quality implements the versioned, read-only quality rules from
// docs/quality-rules.md.
//
// A finding is a review candidate, never a verdict: nothing here deletes a file
// or talks to Sonarr/Radarr. Missing metadata is unknown, not proof of bad
// quality, so a rule only fires when every fact it needs is known and positive.
//
// Resolution decisions use video width, never height: a 1920x960 file is
// letterboxed, not defective, while a 720x576 DVD-tier file is worth a look.
package quality

import "sort"

// Rule identifiers and their version. These strings persist in
// quality_findings and compose the stable finding id.
const (
	RuleSDWidth     = "sd-width"
	RuleLowBitrate  = "low-bitrate"
	RuleVersionV1   = "v1"
	RulesVersion    = RuleSDWidth + ":" + RuleVersionV1 + "," + RuleLowBitrate + ":" + RuleVersionV1
	ConfidenceLow   = "low"
	ConfidenceHigh  = "high"
	ConfidenceMed   = "medium"
	SDWidthMaxWidth = 720
	LowBitrateFloor = 1_000_000
	LowBitrateWidth = 1280
)

// Media is the subset of a catalog row the rules read. Zero values mean
// unknown; the caller must not fabricate them from the source file or runtime.
type Media struct {
	ItemID    string
	ItemName  string
	ItemType  string
	Width     int64
	Height    int64
	Bitrate   int64
	Codec     string
	Container string
}

// Facts is the evidence attached to a finding. Only known values are present,
// which is also the API's `facts` object shape.
type Facts struct {
	Width     *int64 `json:"width,omitempty"`
	Height    *int64 `json:"height,omitempty"`
	Bitrate   *int64 `json:"bitrate,omitempty"`
	Codec     string `json:"codec,omitempty"`
	Container string `json:"container,omitempty"`
}

// Finding is one explainable rule hit. The id is stable across recomputes so a
// client can keep selection while scores change.
type Finding struct {
	ID       string
	ItemID   string
	ItemName string
	ItemType string
	// SeriesName is the parent show for episodes; empty for movies.
	SeriesName string
	// SeriesID is that show's catalog id, so a client can tell which rows an
	// ignored show would cover.
	SeriesID    string
	RuleID      string
	RuleVersion string
	Confidence  string
	Score       int
	Reason      string
	Facts       Facts
}

// Evaluate applies every rule to one item. Unknown values never produce a
// finding, and each rule has its own known-facts precondition.
func Evaluate(m Media) []Finding {
	findings := make([]Finding, 0, 2)
	if f, ok := sdWidthV1(m); ok {
		findings = append(findings, f)
	}
	if f, ok := lowBitrateV1(m); ok {
		findings = append(findings, f)
	}
	return findings
}

// sdWidthV1 flags a known video width of 720px or lower.
func sdWidthV1(m Media) (Finding, bool) {
	if m.Width <= 0 || m.Width > SDWidthMaxWidth {
		return Finding{}, false
	}
	return newFinding(m, RuleSDWidth,
		ConfidenceHigh, 90,
		"Video width is 720px or lower; review for a higher-resolution source."), true
}

// lowBitrateV1 flags a known video bitrate below 1 Mbps at a known width of at
// least 1280px. It needs both facts: a missing bitrate is unknown, not low.
func lowBitrateV1(m Media) (Finding, bool) {
	if m.Bitrate <= 0 || m.Width < LowBitrateWidth || m.Bitrate >= LowBitrateFloor {
		return Finding{}, false
	}
	return newFinding(m, RuleLowBitrate,
		ConfidenceLow, 60,
		"Video bitrate is below 1 Mbps at 1280px or wider; verify the source."), true
}

func newFinding(m Media, ruleID, confidence string, score int, reason string) Finding {
	return Finding{
		ID:          FindingID(m.ItemID, ruleID, RuleVersionV1),
		ItemID:      m.ItemID,
		ItemName:    m.ItemName,
		ItemType:    m.ItemType,
		RuleID:      ruleID,
		RuleVersion: RuleVersionV1,
		Confidence:  confidence,
		Score:       score,
		Reason:      reason,
		Facts: Facts{
			Width:     knownInt(m.Width),
			Height:    knownInt(m.Height),
			Bitrate:   knownInt(m.Bitrate),
			Codec:     m.Codec,
			Container: m.Container,
		},
	}
}

// FindingID builds the contract's stable id: <item_id>:<rule_id>:<rule_version>.
func FindingID(itemID, ruleID, ruleVersion string) string {
	return itemID + ":" + ruleID + ":" + ruleVersion
}

// Sort orders findings by score descending, then item name ascending, then item
// id, as docs/quality-rules.md specifies.
func Sort(findings []Finding) {
	sort.SliceStable(findings, func(i, j int) bool {
		a, b := findings[i], findings[j]
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if a.ItemName != b.ItemName {
			return a.ItemName < b.ItemName
		}
		if a.ItemID != b.ItemID {
			return a.ItemID < b.ItemID
		}
		return a.ID < b.ID
	})
}

func knownInt(v int64) *int64 {
	if v <= 0 {
		return nil
	}
	return &v
}
