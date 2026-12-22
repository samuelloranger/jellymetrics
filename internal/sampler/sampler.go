// Package sampler turns repeated Jellyfin /Sessions snapshots into observed
// watch time.
//
// Observed time is the only watch time JellyMetrics can defend: Jellyfin's
// activity log records plays, not durations, and pairing start/stop rows would
// invent numbers. Here a sample earns credit only when two consecutive
// snapshots of the same session, same item and same user show the playback
// position advancing while the session is active, unpaused and sampled inside a
// short gap. Credit is capped by elapsed wall time so a seek, a scrubbing
// client or a clock jump cannot inflate it.
package sampler

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/jellyfin"
	"github.com/samuelloranger/jellymetrics/internal/ports"
)

const (
	// SampleInterval is how often live sessions are sampled.
	SampleInterval = 20 * time.Second

	// MaxSampleGap is the longest wall-clock gap between two snapshots that can
	// still be credited. Three missed samples mean the app cannot vouch for what
	// happened, so the interval earns nothing.
	MaxSampleGap = 3 * SampleInterval

	// SeekTolerance is how far the playback position may legitimately run ahead
	// of wall time (player buffering, rounding) before an advance is treated as
	// a seek. Anything beyond it earns no credit at all.
	SeekTolerance = 5 * time.Second

	// ResumeWindow is how soon a vanished session must reappear to continue the
	// same sitting. It matches the two-minute play dedupe window: past it,
	// playing the item again is a new watch.
	ResumeWindow = 2 * time.Minute

	// sittingMarker separates a session key from the start of its sitting.
	sittingMarker = "|@"

	// sessionKeySeparator cannot appear in a Jellyfin id.
	sessionKeySeparator = "|"
)

// SessionSource is the Jellyfin sessions endpoint this package needs.
type SessionSource interface {
	Sessions(ctx context.Context) ([]jellyfin.Session, error)
}

// Sampler persists observed samples through ports.Store and computes credit
// from the previously persisted sample. It holds no in-memory history, so a
// restart simply resumes from what the database already knows.
type Sampler struct {
	Store  ports.Store
	Source SessionSource
	// Now is injectable for tests; time.Now when nil.
	Now func() time.Time
	// MaxGap overrides MaxSampleGap when positive.
	MaxGap time.Duration
	// SeekTolerance overrides the package value when positive.
	SeekTolerance time.Duration
	// Logger is optional; slog.Default() when nil.
	Logger *slog.Logger
}

// Result reports what one sampling tick did.
type Result struct {
	SampledAt     time.Time
	Considered    int // live sessions carrying a playable item
	Credited      int // samples that earned watch time
	CreditSeconds int64
	Closed        int // rows marked inactive because the session disappeared
	Samples       []ports.ObservedSample
}

func (s *Sampler) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Sampler) maxGap() time.Duration {
	if s.MaxGap > 0 {
		return s.MaxGap
	}
	return MaxSampleGap
}

func (s *Sampler) seekTolerance() time.Duration {
	if s.SeekTolerance > 0 {
		return s.SeekTolerance
	}
	return SeekTolerance
}

func (s *Sampler) logger() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}

// SessionKey identifies what a player is showing: the session, the user and the
// item. When a session switches item the key changes, so the old row closes and
// the new play starts without inheriting a position baseline.
//
// Jellyfin derives the session id from the device, so this key repeats every
// time the same device plays the same item; sittingKey tells those apart.
func SessionKey(sess jellyfin.Session, itemID string) string {
	parts := []string{sess.UserID, sess.ID, itemID}
	if sess.ID == "" {
		// Some clients register without a session id. Device identity is the
		// best stable stand-in and keeps consecutive samples on one row.
		parts[1] = sess.DeviceID
		if parts[1] == "" {
			parts[1] = sess.DeviceName
		}
		if parts[1] == "" {
			parts[1] = "unknown-session"
		}
	}
	return strings.Join(parts, sessionKeySeparator)
}

// sittingKey is the stored key of one sitting: the session key plus its start.
func sittingKey(sessionKey string, startedAt time.Time) string {
	return sessionKey + sittingMarker + strconv.FormatInt(startedAt.Unix(), 10)
}

// sessionKeyOf strips the sitting start from a stored key. Rows written before
// sittings had their own key are returned unchanged.
func sessionKeyOf(stored string) string {
	at := strings.LastIndex(stored, sittingMarker)
	if at < 0 {
		return stored
	}
	if _, err := strconv.ParseInt(stored[at+len(sittingMarker):], 10, 64); err != nil {
		return stored
	}
	return stored[:at]
}

// Sample reads /Sessions once, credits valid advances and persists one row per
// session. Sessions that vanished since the previous tick are closed.
func (s *Sampler) Sample(ctx context.Context) (Result, error) {
	now := s.now()
	res := Result{SampledAt: now}

	previous, err := s.Store.ListResumableSessions(ctx, now.Add(-ResumeWindow))
	if err != nil {
		return res, fmt.Errorf("sampler: load resumable sessions: %w", err)
	}
	sessions, err := s.Source.Sessions(ctx)
	if err != nil {
		return res, fmt.Errorf("sampler: list jellyfin sessions: %w", err)
	}

	prevByKey := make(map[string]ports.ObservedSession, len(previous))
	for _, p := range previous {
		if p.IsActive && now.Sub(p.LastSampleAt) > ResumeWindow {
			// Sampling stopped while this was open, so nobody saw it end. Close it
			// where it was last seen instead of letting a later watch extend it.
			if err := s.closeSession(ctx, &res, p, p.LastSampleAt); err != nil {
				return res, err
			}
			continue
		}
		prevByKey[sessionKeyOf(p.SessionKey)] = p
	}

	seen := make(map[string]struct{}, len(sessions))
	for _, sess := range sessions {
		if sess.NowPlayingItem == nil || sess.NowPlayingItem.ID == "" {
			continue
		}
		if sess.UserID == "" {
			// Playback that cannot be attributed to a user is not this app's
			// business (plugin sessions, server-side notifications).
			continue
		}
		sessionKey := SessionKey(sess, sess.NowPlayingItem.ID)
		seen[sessionKey] = struct{}{}
		if sess.PlayState.PositionTicks == nil {
			// No position means no observable progress. Leave the existing row
			// alone rather than closing a session that is probably still open.
			continue
		}
		prev, known := prevByKey[sessionKey]
		key := prev.SessionKey
		if !known {
			key = sittingKey(sessionKey, now)
		}
		res.Considered++

		// First sighting of this session: record what is playing, so a play of
		// an item the daily catalog sync has not reached still has a name and a
		// show instead of rendering as "Unknown item". Naming is cosmetic, so a
		// failure never costs the sample.
		if !known {
			if err := s.Store.EnsureMediaItem(ctx, ports.MediaItemStub{
				ID:         sess.NowPlayingItem.ID,
				Name:       sess.NowPlayingItem.Name,
				Type:       sess.NowPlayingItem.Type,
				SeriesID:   sess.NowPlayingItem.SeriesID,
				SeriesName: sess.NowPlayingItem.SeriesName,
				SeenAt:     now,
			}); err != nil {
				s.logger().Warn("sampler: record media item", "item", sess.NowPlayingItem.ID, "error", err.Error())
			}
		}

		position := *sess.PlayState.PositionTicks
		credit := creditFor(prev, now, position, sess, s.maxGap(), s.seekTolerance())

		previousTotal := prev.ObservedSeconds
		if previousTotal < 0 {
			previousTotal = 0
		}
		sample := ports.ObservedSample{
			SessionKey:      key,
			UserID:          sess.UserID,
			ItemID:          sess.NowPlayingItem.ID,
			SampleAt:        now,
			PositionTicks:   position,
			ObservedSeconds: previousTotal + credit,
			PlayMethod:      sess.PlayState.PlayMethod,
			DeviceName:      sess.DeviceName,
			ClientName:      sess.Client,
			// A paused player is still an open session; the credit rule (not the
			// active flag) is what refuses to count paused time.
			Active: sess.IsActive,
			Paused: sess.PlayState.IsPaused,
		}
		if err := s.Store.SaveObservedSample(ctx, sample); err != nil {
			return res, fmt.Errorf("sampler: save sample for %s: %w", key, err)
		}
		res.Samples = append(res.Samples, sample)
		if credit > 0 {
			res.Credited++
			res.CreditSeconds += credit
		}
	}

	// Close rows whose session is gone.
	for sessionKey, prev := range prevByKey {
		if _, ok := seen[sessionKey]; ok || !prev.IsActive {
			continue
		}
		if err := s.closeSession(ctx, &res, prev, now); err != nil {
			return res, err
		}
	}

	if res.Considered == 0 && res.Closed == 0 {
		s.logger().Debug("sampler: no live playback")
	}
	return res, nil
}

// closeSession marks prev ended at the given instant. The store keys on the
// session key, so a zero-credit inactive sample is the close signal.
func (s *Sampler) closeSession(ctx context.Context, res *Result, prev ports.ObservedSession, at time.Time) error {
	closeSample := ports.ObservedSample{
		SessionKey:      prev.SessionKey,
		UserID:          prev.UserID,
		ItemID:          prev.ItemID,
		SampleAt:        at,
		PositionTicks:   prev.LastPositionTicks,
		ObservedSeconds: prev.ObservedSeconds,
		Active:          false,
	}
	if err := s.Store.SaveObservedSample(ctx, closeSample); err != nil {
		return fmt.Errorf("sampler: close session %s: %w", prev.SessionKey, err)
	}
	res.Samples = append(res.Samples, closeSample)
	res.Closed++
	return nil
}

// creditFor applies the observed-time rule to one consecutive pair.
//
// Credit requires: the row exists, it belongs to the same user and item, the
// session was and is active, playback is not paused, the gap is short, time
// moved forward, the position advanced, and the advance does not outrun wall
// time. The result is min(advanced, elapsed) so a seek can never add time.
func creditFor(prev ports.ObservedSession, now time.Time, position int64, sess jellyfin.Session, maxGap, seekTolerance time.Duration) int64 {
	if prev.SessionKey == "" || !prev.IsActive {
		return 0
	}
	if prev.UserID != sess.UserID || prev.ItemID != sess.NowPlayingItem.ID {
		return 0
	}
	if !sess.IsActive || sess.PlayState.IsPaused {
		return 0
	}
	elapsed := now.Sub(prev.LastSampleAt)
	if elapsed <= 0 || elapsed > maxGap {
		return 0
	}
	delta := position - prev.LastPositionTicks
	if delta <= 0 {
		return 0
	}

	advanced := jellyfin.TicksToSeconds(delta)
	elapsedSeconds := int64(elapsed / time.Second)
	allowed := elapsedSeconds + int64(seekTolerance/time.Second)
	if advanced > allowed {
		// Position jumped further than wall time allows: a seek or a clock
		// change, not playback.
		return 0
	}
	if advanced > elapsedSeconds {
		return elapsedSeconds
	}
	return advanced
}
