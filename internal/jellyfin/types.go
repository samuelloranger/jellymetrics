package jellyfin

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// serverTimeLayouts are the shapes Jellyfin 12.4.0 emits for DateTime values.
// The default JSON profile is PascalCase and writes UTC instants with a "Z"
// suffix; a few builds omit the zone on server-local values, so those are read
// as UTC rather than dropped.
var serverTimeLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05.999999999",
	"2006-01-02T15:04:05",
}

// ParseTime parses a Jellyfin date-time string into a UTC instant.
func ParseTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, errors.New("jellyfin: empty date-time")
	}
	for _, layout := range serverTimeLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("jellyfin: unrecognised date-time %q", s)
}

// FormatTime renders an instant the way Jellyfin query parameters expect.
func FormatTime(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// SystemInfo is the subset of GET /System/Info JellyMetrics uses.
type SystemInfo struct {
	ServerName  string `json:"ServerName"`
	Version     string `json:"Version"`
	ID          string `json:"Id"`
	ProductName string `json:"ProductName"`
}

// SystemInfo fetches server identity and version. It doubles as the settings
// page connection test.
func (c *Client) SystemInfo(ctx context.Context) (SystemInfo, error) {
	var info SystemInfo
	if err := c.get(ctx, "/System/Info", &info); err != nil {
		return SystemInfo{}, err
	}
	return info, nil
}

// User is one Jellyfin user. Hidden users are returned like any other user:
// the hidden flag lives on the user policy and is preserved for the store.
type User struct {
	ID               string
	Name             string
	IsHidden         bool
	IsDisabled       bool
	IsAdministrator  bool
	EnableAllFolders bool
	LastActivityDate *time.Time
}

type userDTO struct {
	ID               string `json:"Id"`
	Name             string `json:"Name"`
	LastActivityDate string `json:"LastActivityDate"`
	Policy           *struct {
		IsHidden         bool `json:"IsHidden"`
		IsDisabled       bool `json:"IsDisabled"`
		IsAdministrator  bool `json:"IsAdministrator"`
		EnableAllFolders bool `json:"EnableAllFolders"`
	} `json:"Policy"`
}

// Users returns every user on the server, including hidden and disabled users.
// It deliberately sends no isHidden filter: filtering here is how analytics
// would silently lose users.
func (c *Client) Users(ctx context.Context) ([]User, error) {
	var dtos []userDTO
	if err := c.get(ctx, "/Users", &dtos); err != nil {
		return nil, err
	}
	users := make([]User, 0, len(dtos))
	for _, dto := range dtos {
		if dto.ID == "" {
			continue
		}
		u := User{
			ID:   dto.ID,
			Name: dto.Name,
			// Jellyfin keeps the hidden flag on the user policy; a nil policy
			// means "not hidden", which is also what the server reports.
			IsHidden:         dto.Policy != nil && dto.Policy.IsHidden,
			IsDisabled:       dto.Policy != nil && dto.Policy.IsDisabled,
			IsAdministrator:  dto.Policy != nil && dto.Policy.IsAdministrator,
			EnableAllFolders: dto.Policy != nil && dto.Policy.EnableAllFolders,
		}
		if dto.LastActivityDate != "" {
			if t, err := ParseTime(dto.LastActivityDate); err == nil {
				u.LastActivityDate = &t
			}
		}
		users = append(users, u)
	}
	return users, nil
}

// ActivityQuery selects one page of the activity log.
//
// The log is append-only and ordered by DateCreated, which maps to the entry
// Date field. Descending pages walk back in time (backfill); ascending pages
// walk forward (polling).
type ActivityQuery struct {
	// StartIndex skips this many records within the selected window.
	StartIndex int
	// Limit caps the page size. Jellyfin applies no cap of its own.
	Limit int
	// MinDate and MaxDate bound the window inclusively. Zero values are unset.
	MinDate time.Time
	MaxDate time.Time
	// Ascending sorts oldest first. The default is newest first.
	Ascending bool
}

func (q ActivityQuery) values() []Option {
	opts := []Option{
		WithQuery("startIndex", strconv.Itoa(q.StartIndex)),
		WithQuery("limit", strconv.Itoa(q.Limit)),
		WithQuery("sortBy", "DateCreated"),
	}
	order := "Descending"
	if q.Ascending {
		order = "Ascending"
	}
	opts = append(opts, WithQuery("sortOrder", order))
	if !q.MinDate.IsZero() {
		opts = append(opts, WithQuery("minDate", FormatTime(q.MinDate)))
	}
	if !q.MaxDate.IsZero() {
		opts = append(opts, WithQuery("maxDate", FormatTime(q.MaxDate)))
	}
	return opts
}

// ActivityEntry is one sanitised activity-log row.
//
// Historical rows carry no duration: Jellyfin records start and stop events
// separately and pairing them would invent watch time. Nothing here exposes a
// duration field on purpose.
type ActivityEntry struct {
	ID       int64
	Name     string
	Type     string
	ItemID   string
	UserID   string
	Date     time.Time
	Overview string
	Severity string
}

// ActivityPage is one page of the activity log plus the server total.
type ActivityPage struct {
	Items            []ActivityEntry
	TotalRecordCount int
	StartIndex       int
}

type activityEntryDTO struct {
	ID       int64  `json:"Id"`
	Name     string `json:"Name"`
	Type     string `json:"Type"`
	ItemID   string `json:"ItemId"`
	UserID   string `json:"UserId"`
	Date     string `json:"Date"`
	Overview string `json:"Overview"`
	Severity string `json:"Severity"`
}

type activityPageDTO struct {
	Items            []activityEntryDTO `json:"Items"`
	TotalRecordCount int                `json:"TotalRecordCount"`
	StartIndex       int                `json:"StartIndex"`
}

// ActivityLogEntries fetches one page from GET /System/ActivityLog/Entries.
func (c *Client) ActivityLogEntries(ctx context.Context, q ActivityQuery) (ActivityPage, error) {
	if q.Limit <= 0 {
		return ActivityPage{}, errors.New("jellyfin: activity log limit must be positive")
	}
	var dto activityPageDTO
	if err := c.get(ctx, "/System/ActivityLog/Entries", &dto, q.values()...); err != nil {
		return ActivityPage{}, err
	}
	page := ActivityPage{
		Items:            make([]ActivityEntry, 0, len(dto.Items)),
		TotalRecordCount: dto.TotalRecordCount,
		StartIndex:       dto.StartIndex,
	}
	for i, item := range dto.Items {
		date, err := ParseTime(item.Date)
		if err != nil {
			return ActivityPage{}, fmt.Errorf("jellyfin: activity entry %d: %w", i, err)
		}
		page.Items = append(page.Items, ActivityEntry{
			ID:       item.ID,
			Name:     item.Name,
			Type:     item.Type,
			ItemID:   item.ItemID,
			UserID:   item.UserID,
			Date:     date,
			Overview: item.Overview,
			Severity: item.Severity,
		})
	}
	return page, nil
}

// PlayerState is the subset of PlayerStateInfo JellyMetrics reads.
type PlayerState struct {
	// PositionTicks is nil when Jellyfin has no position for the session.
	PositionTicks *int64
	IsPaused      bool
	PlayMethod    string
}

// Item is the subset of BaseItemDto JellyMetrics reads.
type Item struct {
	ID         string
	Name       string
	Type       string
	SeriesID   string
	SeriesName string
}

// SessionUser identifies an additional user sharing a session. It has no
// playback position of its own, so only the primary user accumulates observed
// time.
type SessionUser struct {
	UserID   string
	UserName string
}

// Session is one live row from GET /Sessions.
type Session struct {
	ID               string
	UserID           string
	UserName         string
	Client           string
	DeviceName       string
	DeviceID         string
	IsActive         bool
	LastActivityDate *time.Time
	PlayState        PlayerState
	NowPlayingItem   *Item
	AdditionalUsers  []SessionUser
}

type sessionDTO struct {
	ID               string `json:"Id"`
	UserID           string `json:"UserId"`
	UserName         string `json:"UserName"`
	Client           string `json:"Client"`
	DeviceName       string `json:"DeviceName"`
	DeviceID         string `json:"DeviceId"`
	IsActive         bool   `json:"IsActive"`
	LastActivityDate string `json:"LastActivityDate"`
	PlayState        *struct {
		PositionTicks *int64 `json:"PositionTicks"`
		IsPaused      bool   `json:"IsPaused"`
		PlayMethod    string `json:"PlayMethod"`
	} `json:"PlayState"`
	NowPlayingItem *struct {
		ID         string `json:"Id"`
		Name       string `json:"Name"`
		Type       string `json:"Type"`
		SeriesID   string `json:"SeriesId"`
		SeriesName string `json:"SeriesName"`
	} `json:"NowPlayingItem"`
	AdditionalUsers []struct {
		UserID   string `json:"UserId"`
		UserName string `json:"UserName"`
	} `json:"AdditionalUsers"`
}

// Sessions fetches every session on the server, active or not. Callers decide
// what counts as playback.
func (c *Client) Sessions(ctx context.Context) ([]Session, error) {
	var dtos []sessionDTO
	if err := c.get(ctx, "/Sessions", &dtos); err != nil {
		return nil, err
	}
	sessions := make([]Session, 0, len(dtos))
	for _, dto := range dtos {
		s := Session{
			ID:         dto.ID,
			UserID:     dto.UserID,
			UserName:   dto.UserName,
			Client:     dto.Client,
			DeviceName: dto.DeviceName,
			DeviceID:   dto.DeviceID,
			IsActive:   dto.IsActive,
		}
		if dto.LastActivityDate != "" {
			if t, err := ParseTime(dto.LastActivityDate); err == nil {
				s.LastActivityDate = &t
			}
		}
		if dto.PlayState != nil {
			s.PlayState = PlayerState{
				PositionTicks: dto.PlayState.PositionTicks,
				IsPaused:      dto.PlayState.IsPaused,
				PlayMethod:    dto.PlayState.PlayMethod,
			}
		}
		if dto.NowPlayingItem != nil {
			s.NowPlayingItem = &Item{
				ID:         dto.NowPlayingItem.ID,
				Name:       dto.NowPlayingItem.Name,
				Type:       dto.NowPlayingItem.Type,
				SeriesID:   dto.NowPlayingItem.SeriesID,
				SeriesName: dto.NowPlayingItem.SeriesName,
			}
		}
		for _, au := range dto.AdditionalUsers {
			s.AdditionalUsers = append(s.AdditionalUsers, SessionUser{UserID: au.UserID, UserName: au.UserName})
		}
		sessions = append(sessions, s)
	}
	return sessions, nil
}
