package jellyfin

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// CatalogQuery selects one page of GET /Items.
type CatalogQuery struct {
	StartIndex int
	Limit      int
	// IncludeItemTypes is a CSV such as "Movie,Episode,Series".
	IncludeItemTypes string
	// UserID scopes the listing to one user's library view. Jellyfin 12 does
	// not answer the same question without it: an unscoped GET /Items lists
	// only part of the library and leaks BoxSets past IncludeItemTypes.
	UserID string
}

func (q CatalogQuery) values() []Option {
	types := strings.TrimSpace(q.IncludeItemTypes)
	if types == "" {
		types = "Movie,Episode,Series"
	}
	opts := []Option{
		WithQuery("Fields", "MediaSources,MediaStreams,Path,Genres,DateCreated"),
		WithQuery("Recursive", "true"),
		WithQuery("IncludeItemTypes", types),
		WithQuery("startIndex", strconv.Itoa(q.StartIndex)),
		WithQuery("limit", strconv.Itoa(q.Limit)),
	}
	if userID := strings.TrimSpace(q.UserID); userID != "" {
		opts = append(opts, WithQuery("userId", userID))
	}
	return opts
}

// CatalogItem is the sanitised subset of BaseItemDto the catalog stores.
type CatalogItem struct {
	ID            string
	Name          string
	Type          string
	Container     string
	Path          string
	SeriesID      string
	DateCreated   *time.Time
	RuntimeTicks  int64
	Width         int64
	Height        int64
	VideoBitrate  int64
	VideoCodec    string
	SizeBytes     int64
	SeasonNumber  *int
	EpisodeNumber *int
	AudioCodecs   []string
	Genres        []string
}

// CatalogPage is one page of GET /Items plus the server total.
type CatalogPage struct {
	Items            []CatalogItem
	TotalRecordCount int
	StartIndex       int
}

type mediaStreamDTO struct {
	Type    string `json:"Type"`
	Width   *int64 `json:"Width"`
	Height  *int64 `json:"Height"`
	BitRate *int64 `json:"BitRate"`
	Codec   string `json:"Codec"`
}

type mediaSourceDTO struct {
	ID           string           `json:"Id"`
	Path         string           `json:"Path"`
	Container    string           `json:"Container"`
	Size         int64            `json:"Size"`
	RunTimeTicks int64            `json:"RunTimeTicks"`
	MediaStreams []mediaStreamDTO `json:"MediaStreams"`
}

type catalogItemDTO struct {
	ID                string           `json:"Id"`
	Name              string           `json:"Name"`
	Type              string           `json:"Type"`
	Container         string           `json:"Container"`
	Path              string           `json:"Path"`
	SeriesID          string           `json:"SeriesId"`
	DateCreated       string           `json:"DateCreated"`
	RunTimeTicks      int64            `json:"RunTimeTicks"`
	ParentIndexNumber *int             `json:"ParentIndexNumber"`
	IndexNumber       *int             `json:"IndexNumber"`
	Genres            []string         `json:"Genres"`
	MediaSources      []mediaSourceDTO `json:"MediaSources"`
}

type catalogPageDTO struct {
	Items            []catalogItemDTO `json:"Items"`
	TotalRecordCount int              `json:"TotalRecordCount"`
	StartIndex       int              `json:"StartIndex"`
}

// Items fetches one catalog page with media sources and streams.
func (c *Client) Items(ctx context.Context, q CatalogQuery) (CatalogPage, error) {
	if q.Limit <= 0 {
		return CatalogPage{}, errors.New("jellyfin: catalog page limit must be positive")
	}
	var dto catalogPageDTO
	if err := c.get(ctx, "/Items", &dto, q.values()...); err != nil {
		return CatalogPage{}, err
	}
	page := CatalogPage{
		Items:            make([]CatalogItem, 0, len(dto.Items)),
		TotalRecordCount: dto.TotalRecordCount,
		StartIndex:       dto.StartIndex,
	}
	for _, item := range dto.Items {
		page.Items = append(page.Items, catalogItemFromDTO(item))
	}
	return page, nil
}

func catalogItemFromDTO(item catalogItemDTO) CatalogItem {
	out := CatalogItem{
		ID:            item.ID,
		Name:          item.Name,
		Type:          item.Type,
		Container:     item.Container,
		Path:          item.Path,
		SeriesID:      item.SeriesID,
		RuntimeTicks:  item.RunTimeTicks,
		SeasonNumber:  item.ParentIndexNumber,
		EpisodeNumber: item.IndexNumber,
		Genres:        item.Genres,
	}
	if item.DateCreated != "" {
		if created, err := ParseTime(item.DateCreated); err == nil {
			out.DateCreated = &created
		}
	}
	if len(item.MediaSources) == 0 {
		return out
	}
	source := item.MediaSources[0]
	if source.Container != "" {
		out.Container = source.Container
	}
	if source.Path != "" {
		out.Path = source.Path
	}
	if out.RuntimeTicks == 0 {
		out.RuntimeTicks = source.RunTimeTicks
	}
	out.SizeBytes = source.Size
	for _, stream := range source.MediaStreams {
		switch stream.Type {
		case "Video":
			if out.Width == 0 && stream.Width != nil {
				out.Width = *stream.Width
			}
			if out.Height == 0 && stream.Height != nil {
				out.Height = *stream.Height
			}
			if out.VideoBitrate == 0 && stream.BitRate != nil {
				out.VideoBitrate = *stream.BitRate
			}
			// The first video stream's codec is the one quality facts report.
			if out.VideoCodec == "" && stream.Codec != "" {
				out.VideoCodec = stream.Codec
			}
		case "Audio":
			if stream.Codec != "" {
				out.AudioCodecs = append(out.AudioCodecs, stream.Codec)
			}
		}
	}
	return out
}

// ItemCounts is the subset of GET /Items/Counts used to sanity-check a sync.
type ItemCounts struct {
	MovieCount   int `json:"MovieCount"`
	SeriesCount  int `json:"SeriesCount"`
	EpisodeCount int `json:"EpisodeCount"`
	ItemCount    int `json:"ItemCount"`
}

// ItemsCounts fetches server-side library counts.
func (c *Client) ItemsCounts(ctx context.Context) (ItemCounts, error) {
	var counts ItemCounts
	if err := c.get(ctx, "/Items/Counts", &counts); err != nil {
		return ItemCounts{}, err
	}
	return counts, nil
}

// Image is one proxied image response.
type Image struct {
	ContentType string
	Data        []byte
}

// maxImageBytes bounds a poster body. Jellyfin's resized primaries are far
// smaller; this only stops a misbehaving server from filling memory.
const maxImageBytes = 8 << 20

// ItemImage fetches GET /Items/{id}/Images/Primary?maxWidth=n.
func (c *Client) ItemImage(ctx context.Context, itemID string, maxWidth int) (Image, error) {
	if err := validateImageID(itemID); err != nil {
		return Image{}, err
	}
	if maxWidth <= 0 {
		maxWidth = 480
	}
	return c.getImage(ctx, "/Items/"+url.PathEscape(itemID)+"/Images/Primary",
		WithQuery("maxWidth", strconv.Itoa(maxWidth)))
}

// UserImage fetches GET /Users/{id}/Images/Primary.
func (c *Client) UserImage(ctx context.Context, userID string) (Image, error) {
	if err := validateImageID(userID); err != nil {
		return Image{}, err
	}
	return c.getImage(ctx, "/Users/"+url.PathEscape(userID)+"/Images/Primary")
}

func validateImageID(id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("jellyfin: image id is required")
	}
	if strings.ContainsAny(id, "/\\") {
		return fmt.Errorf("jellyfin: image id %q is not a plain id", id)
	}
	return nil
}

func (c *Client) getImage(ctx context.Context, path string, opts ...Option) (Image, error) {
	body, contentType, err := c.getBytes(ctx, path, "image/*", maxImageBytes, opts...)
	if err != nil {
		return Image{}, err
	}
	image := Image{ContentType: contentType, Data: body}
	if !isImageContentType(contentType) {
		return Image{}, fmt.Errorf("jellyfin: %s returned non-image content type %q", path, contentType)
	}
	return image, nil
}

func isImageContentType(value string) bool {
	mediaType, _, _ := strings.Cut(value, ";")
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(mediaType)), "image/")
}
