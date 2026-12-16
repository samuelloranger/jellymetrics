package analytics

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// ErrUserNotFound is returned when a user detail request names a user the
// synced users table does not know.
var ErrUserNotFound = errors.New("user not found")

// Play method labels from docs/api-contract.md. Anything Jellyfin reports that
// is not one of the three known methods is grouped under Unknown.
const (
	PlayMethodDirectPlay   = "DirectPlay"
	PlayMethodDirectStream = "DirectStream"
	PlayMethodTranscode    = "Transcode"
	PlayMethodUnknown      = "Unknown"
)

// playMethodOrder is the deterministic order methods appear in a response.
var playMethodOrder = []string{
	PlayMethodDirectPlay,
	PlayMethodDirectStream,
	PlayMethodTranscode,
	PlayMethodUnknown,
}

// NormalizePlayMethod maps a stored Jellyfin play method onto the contract's
// four labels. Empty and unrecognized values become Unknown.
func NormalizePlayMethod(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "directplay":
		return PlayMethodDirectPlay
	case "directstream":
		return PlayMethodDirectStream
	case "transcode":
		return PlayMethodTranscode
	default:
		return PlayMethodUnknown
	}
}

const (
	// SeriesPlaysLimit caps the series list on /users/{user_id}.
	SeriesPlaysLimit = 5
	// UserDetailRecentLimit caps the recent activity list on /users/{user_id}.
	UserDetailRecentLimit = 10
)

// GenrePlays is one genre's play count. A title with several genres adds one
// play to each, so genre counts can add up to more than the unique play total.
type GenrePlays struct {
	Genre string
	Plays int
}

// GenrePlayCounts is the genre ranking plus the unique play total it was
// ranked against.
type GenrePlayCounts struct {
	Genres     []GenrePlays
	TotalPlays int
}

// SeriesPlays is one show's (or movie's) play count.
type SeriesPlays struct {
	Name  string
	Plays int
}

// SessionStat is one observed session's watch time inside the range, with the
// metadata needed to split it by device and play method.
type SessionStat struct {
	SessionKey      string
	UserID          string
	UserName        string
	DeviceName      string
	ClientName      string
	PlayMethod      string
	ObservedSeconds int64
}

// PlaybackMethod is one row of the playback method split.
type PlaybackMethod struct {
	Method               string
	Sessions             int
	ObservedWatchSeconds int64
	SharePercent         float64
}

// PlaybackDevice is one device/client pair in the playback split.
type PlaybackDevice struct {
	DeviceName           string
	ClientName           string
	Sessions             int
	ObservedWatchSeconds int64
}

// PlaybackUser is one user's observed and transcoded time.
type PlaybackUser struct {
	UserID               string
	UserName             string
	TranscodedSeconds    int64
	ObservedWatchSeconds int64
}

// GenresReport is the /genres payload.
type GenresReport struct {
	Range      string
	Genres     []GenrePlays
	TotalPlays int
	Coverage   Coverage
}

// PlaybackReport is the /playback payload.
type PlaybackReport struct {
	Range    string
	Methods  []PlaybackMethod
	Devices  []PlaybackDevice
	Users    []PlaybackUser
	Coverage Coverage
}

// UserDetail is the /users/{user_id} payload.
type UserDetail struct {
	Range                string
	UserID               string
	UserName             string
	Plays                int
	ObservedWatchSeconds int64
	ActiveDays           int
	LastWatchedAt        *time.Time
	Series               []SeriesPlays
	Genres               []GenrePlays
	Devices              []PlaybackDevice
	PlayMethods          []PlaybackMethod
	PeakHour             *int
	RecentActivity       []ActivityRow
	Coverage             Coverage
}

// Genres ranks genres by plays over the range. A title with several genres
// counts once per genre, so the counts overlap the unique play total.
func (s *Service) Genres(ctx context.Context, req RangeRequest) (GenresReport, error) {
	window, label, info, now, err := s.resolveWindow(ctx, req)
	if err != nil {
		return GenresReport{}, err
	}
	counts, err := s.store.GenrePlaysInRange(ctx, window.From, window.To, "")
	if err != nil {
		return GenresReport{}, fmt.Errorf("analytics: genres: %w", err)
	}
	genres := counts.Genres
	if genres == nil {
		genres = []GenrePlays{}
	}
	return GenresReport{
		Range:      label,
		Genres:     genres,
		TotalPlays: counts.TotalPlays,
		Coverage:   info.coverageAt(window, now),
	}, nil
}

// Playback splits observed sessions by play method, device, and user. Every
// number comes from credited samples, so an untracked range is all empty lists.
func (s *Service) Playback(ctx context.Context, req RangeRequest) (PlaybackReport, error) {
	window, label, info, now, err := s.resolveWindow(ctx, req)
	if err != nil {
		return PlaybackReport{}, err
	}
	stats, err := s.store.SessionStatsInRange(ctx, window.From, window.To, "")
	if err != nil {
		return PlaybackReport{}, fmt.Errorf("analytics: playback sessions: %w", err)
	}
	return PlaybackReport{
		Range:    label,
		Methods:  summarizeMethods(stats),
		Devices:  summarizeDevices(stats),
		Users:    summarizeUsers(stats),
		Coverage: info.coverageAt(window, now),
	}, nil
}

// UserDetail answers "how did one person watch over the range?". It returns
// ErrUserNotFound for an id the synced users table does not know.
func (s *Service) UserDetail(ctx context.Context, userID string, req RangeRequest) (UserDetail, error) {
	window, label, info, now, err := s.resolveWindow(ctx, req)
	if err != nil {
		return UserDetail{}, err
	}
	users, err := s.store.ListUsers(ctx)
	if err != nil {
		return UserDetail{}, fmt.Errorf("analytics: user detail users: %w", err)
	}
	var user UserPlays
	found := false
	for _, candidate := range users {
		if candidate.UserID == userID {
			user, found = candidate, true
			break
		}
	}
	if !found {
		return UserDetail{}, fmt.Errorf("%w: %q", ErrUserNotFound, userID)
	}

	plays, err := s.store.PlaysInRange(ctx, window.From, window.To)
	if err != nil {
		return UserDetail{}, fmt.Errorf("analytics: user detail plays: %w", err)
	}
	userPlays := make([]Play, 0, len(plays))
	for _, play := range plays {
		if play.UserID == userID {
			userPlays = append(userPlays, play)
		}
	}
	genreCounts, err := s.store.GenrePlaysInRange(ctx, window.From, window.To, userID)
	if err != nil {
		return UserDetail{}, fmt.Errorf("analytics: user detail genres: %w", err)
	}
	series, err := s.store.SeriesPlaysInRange(ctx, window.From, window.To, userID)
	if err != nil {
		return UserDetail{}, fmt.Errorf("analytics: user detail series: %w", err)
	}
	stats, err := s.store.SessionStatsInRange(ctx, window.From, window.To, userID)
	if err != nil {
		return UserDetail{}, fmt.Errorf("analytics: user detail sessions: %w", err)
	}
	recent, err := s.store.RecentActivityForUser(ctx, userID, UserDetailRecentLimit)
	if err != nil {
		return UserDetail{}, fmt.Errorf("analytics: user detail recent activity: %w", err)
	}

	var observed int64
	for _, stat := range stats {
		observed += stat.ObservedSeconds
	}
	genres := genreCounts.Genres
	if genres == nil {
		genres = []GenrePlays{}
	}
	if series == nil {
		series = []SeriesPlays{}
	}
	if recent == nil {
		recent = []ActivityRow{}
	}
	return UserDetail{
		Range:                label,
		UserID:               user.UserID,
		UserName:             user.UserName,
		Plays:                len(userPlays),
		ObservedWatchSeconds: observed,
		ActiveDays:           activeDays(userPlays, info.location),
		LastWatchedAt:        newestPlayStart(userPlays),
		Series:               series,
		Genres:               genres,
		Devices:              summarizeDevices(stats),
		PlayMethods:          summarizeMethods(stats),
		PeakHour:             peakHour(userPlays, info.location),
		RecentActivity:       recent,
		Coverage:             info.coverageAt(window, now),
	}, nil
}

// TopTitlesLimit caps the most-watched leaderboard.
const TopTitlesLimit = 10

// TopTitles ranks what the household watches most: episodes grouped by their
// series, everything else by title. Ranking is by plays because plays cover
// the imported history while observed seconds only exist since tracking
// began; observed seconds ride along as secondary context (nil while watch
// time is not tracked). Plays whose item left the catalog have no name to
// rank under: they still count in TotalPlays, mirroring SeriesPlaysInRange.
func (s *Service) TopTitles(ctx context.Context, req RangeRequest) (TopTitlesReport, error) {
	window, label, info, now, err := s.resolveWindow(ctx, req)
	if err != nil {
		return TopTitlesReport{}, err
	}
	plays, err := s.store.PlaysInRange(ctx, window.From, window.To)
	if err != nil {
		return TopTitlesReport{}, fmt.Errorf("analytics: top titles plays: %w", err)
	}
	coverage := info.coverageAt(window, now)

	// groupOf resolves the leaderboard key for one play or row: episodes
	// group by series, everything else by item. An episode whose series row
	// is not synced has a series id but no series name to rank under, so it
	// is not ranked (it still counts in TotalPlays).
	groupOf := func(itemID, seriesID, seriesName, itemName, itemType string) (string, string, string, bool) {
		if seriesID != "" {
			if seriesName == "" {
				return "", "", "", false
			}
			return seriesID, seriesName, "Series", true
		}
		if itemID == "" || itemName == "" {
			return "", "", "", false
		}
		return itemID, itemName, itemType, true
	}

	// Observed seconds come from the merged activity rows, not the play
	// list: deduplication keeps the activity-log start and drops the
	// matched live play, so per-play ObservedSeconds would read zero for
	// exactly the plays that were tracked. The merged row carries the
	// session's credited seconds as DurationSeconds.
	rows, err := s.store.ActivityRowsInRange(ctx, window.From, window.To)
	if err != nil {
		return TopTitlesReport{}, fmt.Errorf("analytics: top titles watch rows: %w", err)
	}
	secondsByGroup := map[string]int64{}
	for _, row := range rows {
		if row.DurationSeconds == nil {
			continue
		}
		if id, _, _, ok := groupOf(row.ItemID, row.SeriesID, row.SeriesName, row.ItemName, row.ItemType); ok {
			secondsByGroup[id] += *row.DurationSeconds
		}
	}

	type group struct {
		title   TitlePlays
		viewers map[string]struct{}
	}
	groups := map[string]*group{}
	for _, play := range plays {
		id, name, itemType, ok := groupOf(play.ItemID, play.SeriesID, play.SeriesName, play.ItemName, play.ItemType)
		if !ok {
			continue
		}
		entry := groups[id]
		if entry == nil {
			entry = &group{
				title:   TitlePlays{ID: id, Name: name, SeriesID: play.SeriesID, ItemType: itemType},
				viewers: map[string]struct{}{},
			}
			groups[id] = entry
		}
		entry.title.Plays++
		if play.UserID != "" {
			entry.viewers[play.UserID] = struct{}{}
		}
	}
	titles := make([]TitlePlays, 0, len(groups))
	for _, entry := range groups {
		entry.title.UniqueViewers = len(entry.viewers)
		if coverage.WatchTimeStatus != WatchNotTracked {
			observed := secondsByGroup[entry.title.ID]
			entry.title.ObservedWatchSeconds = &observed
		}
		titles = append(titles, entry.title)
	}
	sort.Slice(titles, func(i, j int) bool {
		if titles[i].Plays != titles[j].Plays {
			return titles[i].Plays > titles[j].Plays
		}
		left, right := int64(0), int64(0)
		if titles[i].ObservedWatchSeconds != nil {
			left = *titles[i].ObservedWatchSeconds
		}
		if titles[j].ObservedWatchSeconds != nil {
			right = *titles[j].ObservedWatchSeconds
		}
		if left != right {
			return left > right
		}
		return titles[i].Name < titles[j].Name
	})
	if len(titles) > TopTitlesLimit {
		titles = titles[:TopTitlesLimit]
	}
	if titles == nil {
		titles = []TitlePlays{}
	}
	return TopTitlesReport{
		Range:      label,
		Titles:     titles,
		TotalPlays: len(plays),
		Coverage:   coverage,
	}, nil
}

// summarizeMethods groups sessions by normalized play method and computes each
// method's share of the observed seconds, in the contract's canonical order.
func summarizeMethods(stats []SessionStat) []PlaybackMethod {
	byMethod := map[string]*PlaybackMethod{}
	var total int64
	for _, stat := range stats {
		total += stat.ObservedSeconds
		method := NormalizePlayMethod(stat.PlayMethod)
		entry := byMethod[method]
		if entry == nil {
			entry = &PlaybackMethod{Method: method}
			byMethod[method] = entry
		}
		entry.Sessions++
		entry.ObservedWatchSeconds += stat.ObservedSeconds
	}
	out := make([]PlaybackMethod, 0, len(byMethod))
	for _, method := range playMethodOrder {
		entry := byMethod[method]
		if entry == nil {
			continue
		}
		if total > 0 {
			entry.SharePercent = float64(entry.ObservedWatchSeconds) * 100 / float64(total)
		}
		out = append(out, *entry)
	}
	return out
}

// summarizeDevices groups sessions by device/client, ranked by observed seconds
// then name. A missing device name stays empty and renders as "Unknown device".
func summarizeDevices(stats []SessionStat) []PlaybackDevice {
	type deviceKey struct{ device, client string }
	byKey := map[deviceKey]*PlaybackDevice{}
	for _, stat := range stats {
		key := deviceKey{device: stat.DeviceName, client: stat.ClientName}
		entry := byKey[key]
		if entry == nil {
			entry = &PlaybackDevice{DeviceName: stat.DeviceName, ClientName: stat.ClientName}
			byKey[key] = entry
		}
		entry.Sessions++
		entry.ObservedWatchSeconds += stat.ObservedSeconds
	}
	out := make([]PlaybackDevice, 0, len(byKey))
	for _, entry := range byKey {
		out = append(out, *entry)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ObservedWatchSeconds != out[j].ObservedWatchSeconds {
			return out[i].ObservedWatchSeconds > out[j].ObservedWatchSeconds
		}
		if out[i].DeviceName != out[j].DeviceName {
			return out[i].DeviceName < out[j].DeviceName
		}
		return out[i].ClientName < out[j].ClientName
	})
	return out
}

// summarizeUsers groups sessions per user and ranks them by transcoded seconds.
func summarizeUsers(stats []SessionStat) []PlaybackUser {
	byUser := map[string]*PlaybackUser{}
	for _, stat := range stats {
		entry := byUser[stat.UserID]
		if entry == nil {
			entry = &PlaybackUser{UserID: stat.UserID, UserName: stat.UserName}
			byUser[stat.UserID] = entry
		}
		if entry.UserName == "" && stat.UserName != "" {
			entry.UserName = stat.UserName
		}
		entry.ObservedWatchSeconds += stat.ObservedSeconds
		if NormalizePlayMethod(stat.PlayMethod) == PlayMethodTranscode {
			entry.TranscodedSeconds += stat.ObservedSeconds
		}
	}
	out := make([]PlaybackUser, 0, len(byUser))
	for _, entry := range byUser {
		out = append(out, *entry)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].TranscodedSeconds != out[j].TranscodedSeconds {
			return out[i].TranscodedSeconds > out[j].TranscodedSeconds
		}
		if out[i].ObservedWatchSeconds != out[j].ObservedWatchSeconds {
			return out[i].ObservedWatchSeconds > out[j].ObservedWatchSeconds
		}
		if out[i].UserName != out[j].UserName {
			return out[i].UserName < out[j].UserName
		}
		return out[i].UserID < out[j].UserID
	})
	return out
}

// activeDays counts distinct local calendar days carrying a play.
func activeDays(plays []Play, loc *time.Location) int {
	days := map[string]struct{}{}
	for _, play := range plays {
		days[play.StartAt.In(loc).Format("2006-01-02")] = struct{}{}
	}
	return len(days)
}

// peakHour is the local hour with the most plays, earliest hour on a tie, nil
// when the range has no plays.
func peakHour(plays []Play, loc *time.Location) *int {
	var counts [HoursPerDay]int
	for _, play := range plays {
		counts[play.StartAt.In(loc).Hour()]++
	}
	best := -1
	for hour, count := range counts {
		if count > 0 && (best < 0 || count > counts[best]) {
			best = hour
		}
	}
	if best < 0 {
		return nil
	}
	hour := best
	return &hour
}

// newestPlayStart returns the newest play start, nil when there is none.
func newestPlayStart(plays []Play) *time.Time {
	var newest *time.Time
	for _, play := range plays {
		if newest == nil || play.StartAt.After(*newest) {
			start := play.StartAt
			newest = &start
		}
	}
	return newest
}
