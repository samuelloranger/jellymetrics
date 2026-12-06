// Package jellyglance imports the playback sessions JellyGlance recorded before
// JellyMetrics replaced it.
//
// JellyGlance measured each session's PlaybackDuration, so those seconds are
// real observations, not a duration inferred by pairing start and stop rows.
// The import stores them as observed samples under a stable
// `jellyglance:<id>` session key, which makes a re-run a no-op rather than a
// double count.
//
// Imported sessions are matched to the activity-log playback start for the same
// user and item. Without that anchor the session would look like a second play
// outside the two-minute dedupe window. Play counts therefore stay exactly what
// the Jellyfin activity log already says; only watch time changes.
package jellyglance

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/ports"
)

const (
	// sampleChunkSeconds matches the live sampler's one-minute granularity, so a
	// range boundary splits imported watch time the same way it splits sampled
	// watch time.
	sampleChunkSeconds = 60
	// maxSessionSeconds rejects a stuck session instead of crediting days.
	maxSessionSeconds = 12 * 60 * 60
	// matchWindow bounds how far before a session's end its activity-log start
	// may sit. The latest start before the end is the session's own start.
	matchWindow = 6 * time.Hour
	// SessionKeyPrefix identifies imported sessions in observed_sessions.
	SessionKeyPrefix = "jellyglance:"
)

// Entry is one row of the JellyGlance playback history the export produces.
type Entry struct {
	ID              string    `json:"id"`
	UserID          string    `json:"user_id"`
	UserName        string    `json:"user_name"`
	ItemID          string    `json:"item_id"`
	ItemName        string    `json:"item_name"`
	SeriesName      string    `json:"series_name"`
	DurationSeconds int64     `json:"duration_seconds"`
	EndedAt         time.Time `json:"ended_at"`
	PlayMethod      string    `json:"play_method"`
	DeviceName      string    `json:"device_name"`
	ClientName      string    `json:"client_name"`
}

// Store is the persistence surface the import needs.
type Store interface {
	// HasUser reports whether the user exists in the synced users table.
	HasUser(ctx context.Context, userID string) (bool, error)
	// PlaybackItemIDs resolves the catalog ids a session may reference.
	PlaybackItemIDs(ctx context.Context, itemID, itemName string) ([]string, error)
	// LatestActivityStartBefore returns the newest activity-log playback start
	// for user across itemIDs inside [since, before), plus the item id it names.
	LatestActivityStartBefore(ctx context.Context, userID string, itemIDs []string, since, before time.Time) (time.Time, string, bool, error)
	SaveObservedSample(ctx context.Context, sample ports.ObservedSample) error
}

// Result reports what one import run did.
type Result struct {
	Read         int
	Imported     int
	Skipped      int
	Matched      int
	Unmatched    int
	TotalSeconds int64
}

// ReadEntries decodes the JSON array produced by the export query.
func ReadEntries(r io.Reader) ([]Entry, error) {
	var entries []Entry
	if err := json.NewDecoder(r).Decode(&entries); err != nil {
		return nil, fmt.Errorf("jellyglance: decode export: %w", err)
	}
	return entries, nil
}

// Import writes every valid entry as an observed session. DryRun reads and
// validates without touching the store.
func Import(ctx context.Context, store Store, entries []Entry, dryRun bool) (Result, error) {
	result := Result{Read: len(entries)}
	for _, entry := range entries {
		start, reason := sessionStart(entry)
		if reason != "" {
			result.Skipped++
			continue
		}

		if !dryRun {
			known, err := store.HasUser(ctx, entry.UserID)
			if err != nil {
				return result, fmt.Errorf("jellyglance: check user %q: %w", entry.UserID, err)
			}
			if !known {
				result.Skipped++
				continue
			}
			itemIDs, err := store.PlaybackItemIDs(ctx, entry.ItemID, entry.ItemName)
			if err != nil {
				return result, fmt.Errorf("jellyglance: resolve item %q: %w", entry.ItemID, err)
			}
			// The resolved episode (when the row stored a series id) is the item
			// the sample belongs to; the series row would label the time wrongly.
			sampleItemID := itemIDs[0]
			if len(itemIDs) > 1 {
				sampleItemID = itemIDs[1]
			}
			matched, matchedItemID, ok, err := store.LatestActivityStartBefore(ctx, entry.UserID, itemIDs,
				entry.EndedAt.Add(-matchWindow), entry.EndedAt.Add(2*time.Minute))
			if err != nil {
				return result, fmt.Errorf("jellyglance: match %q: %w", entry.ID, err)
			}
			if !ok {
				result.Unmatched++
			} else {
				result.Matched++
				start = matched
				// The session item must equal the activity row's item, or the
				// two-minute dedupe cannot pair them and the play counts twice.
				sampleItemID = matchedItemID
			}
			if err := writeSamples(ctx, store, entry, sampleItemID, start); err != nil {
				return result, err
			}
		}

		result.Imported++
		result.TotalSeconds += entry.DurationSeconds
	}
	return result, nil
}

// sessionStart validates one row and derives the session start cold, before any
// activity-log match. A non-empty reason means the row is skipped.
func sessionStart(entry Entry) (time.Time, string) {
	switch {
	case entry.ID == "":
		return time.Time{}, "missing id"
	case entry.UserID == "" || entry.ItemID == "":
		return time.Time{}, "missing user or item"
	case entry.EndedAt.IsZero():
		return time.Time{}, "missing end time"
	case entry.DurationSeconds <= 0:
		return time.Time{}, "non-positive duration"
	case entry.DurationSeconds > maxSessionSeconds:
		return time.Time{}, "duration over 12h"
	}
	return entry.EndedAt.UTC().Add(-time.Duration(entry.DurationSeconds) * time.Second), ""
}

// writeSamples spreads one measured duration across one-minute samples. The
// cumulative totals mirror the live sampler, so the store credits each delta and
// a re-run credits nothing.
func writeSamples(ctx context.Context, store Store, entry Entry, itemID string, start time.Time) error {
	remaining := entry.DurationSeconds
	var credited int64
	at := start
	for remaining > 0 {
		chunk := int64(sampleChunkSeconds)
		if remaining < chunk {
			chunk = remaining
		}
		at = at.Add(time.Duration(chunk) * time.Second)
		credited += chunk
		remaining -= chunk

		err := store.SaveObservedSample(ctx, ports.ObservedSample{
			SessionKey:      SessionKeyPrefix + entry.ID,
			UserID:          entry.UserID,
			ItemID:          itemID,
			SampleAt:        at,
			ObservedSeconds: credited,
			PlayMethod:      entry.PlayMethod,
			DeviceName:      entry.DeviceName,
			ClientName:      entry.ClientName,
			Active:          false,
		})
		if err != nil {
			return fmt.Errorf("jellyglance: save session %q: %w", entry.ID, err)
		}
	}
	return nil
}
