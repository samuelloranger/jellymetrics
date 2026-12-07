package analytics

import (
	"context"
	"fmt"
	"time"
)

// LiveStaleAfter is how old the last sample of a session may be before the
// live panel stops claiming it is running. The sampler ticks every 20 seconds,
// so three missed ticks mean the app can no longer vouch for the session.
const LiveStaleAfter = time.Minute

// LiveSession is one playback session the sampler saw recently and still
// considers open. Position is the last sampled position, never an estimate.
type LiveSession struct {
	SessionKey      string
	UserID          string
	UserName        string
	ItemID          string
	ItemName        string
	ItemType        string
	SeriesID        string
	SeriesName      string
	SeasonNumber    *int
	EpisodeNumber   *int
	PositionTicks   int64
	RuntimeTicks    int64
	PlayMethod      string
	DeviceName      string
	ClientName      string
	Paused          bool
	StartedAt       time.Time
	LastSampleAt    time.Time
	ObservedSeconds int64
}

// LiveReport is the /live payload.
type LiveReport struct {
	Sessions    []LiveSession
	GeneratedAt time.Time
}

// Live lists sessions the sampler is still seeing. It reads session rows only,
// so a Jellyfin outage shows nothing rather than inventing playback the app has
// not observed.
func (s *Service) Live(ctx context.Context) (LiveReport, error) {
	now := s.now()
	sessions, err := s.store.LiveSessions(ctx, now.Add(-LiveStaleAfter))
	if err != nil {
		return LiveReport{}, fmt.Errorf("analytics: live sessions: %w", err)
	}
	for i := range sessions {
		sessions[i].PlayMethod = NormalizePlayMethod(sessions[i].PlayMethod)
	}
	if sessions == nil {
		sessions = []LiveSession{}
	}
	return LiveReport{Sessions: sessions, GeneratedAt: now}, nil
}
