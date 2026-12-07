package jellyfin

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestItemsParsesCatalogPage(t *testing.T) {
	client, lastURL := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got, want := r.URL.Path, "/Items"; got != want {
			t.Errorf("path = %q, want %q", got, want)
		}
		if got, want := r.Header.Get("Authorization"), `MediaBrowser Token="`+testAPIKey+`"`; got != want {
			t.Errorf("Authorization = %q, want %q", got, want)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{
			"Items": [
				{
					"Id": "item-1",
					"Name": "A Movie",
					"Type": "Movie",
					"Container": "mp4",
					"SeriesId": "series-1",
					"DateCreated": "2026-01-02T03:04:05.0000000Z",
					"RunTimeTicks": 72000000000,
					"Genres": ["Drama", "Sci-Fi"],
					"MediaSources": [
						{
							"Id": "source-1",
							"Path": "/media/a movie.mkv",
							"Container": "mkv",
							"Size": 123456789,
							"Bitrate": 4000000,
							"RunTimeTicks": 72000000000,
							"MediaStreams": [
								{"Type": "Video", "Width": 1920, "Height": 1080, "BitRate": 3500000, "Codec": "h264"},
								{"Type": "Audio", "Codec": "aac"},
								{"Type": "Audio", "Codec": "eac3"},
								{"Type": "Subtitle", "Codec": "srt"}
							]
						}
					]
				},
				{
					"Id": "episode-1",
					"Name": "Pilot",
					"Type": "Episode",
					"SeriesId": "series-1",
					"ParentIndexNumber": 1,
					"IndexNumber": 2,
					"MediaSources": []
				}
			],
			"TotalRecordCount": 42,
			"StartIndex": 200
		}`)
	})

	page, err := client.Items(context.Background(), CatalogQuery{StartIndex: 200, Limit: 50, UserID: "user-1"})
	if err != nil {
		t.Fatalf("Items: %v", err)
	}

	query := lastURL.Query()
	for key, want := range map[string]string{
		"Recursive":        "true",
		"IncludeItemTypes": "Movie,Episode,Series",
		"startIndex":       "200",
		"limit":            "50",
		"userId":           "user-1",
	} {
		if got := query.Get(key); got != want {
			t.Errorf("query %s = %q, want %q", key, got, want)
		}
	}
	if fields := query.Get("Fields"); !strings.Contains(fields, "MediaSources") || !strings.Contains(fields, "MediaStreams") {
		t.Errorf("Fields = %q", fields)
	}

	if page.TotalRecordCount != 42 || page.StartIndex != 200 || len(page.Items) != 2 {
		t.Fatalf("page = %#v", page)
	}
	movie := page.Items[0]
	if movie.ID != "item-1" || movie.Name != "A Movie" || movie.Type != "Movie" {
		t.Fatalf("movie = %#v", movie)
	}
	if movie.Width != 1920 || movie.Height != 1080 {
		t.Fatalf("dimensions = %dx%d", movie.Width, movie.Height)
	}
	if movie.VideoBitrate != 3500000 {
		t.Fatalf("bitrate = %d", movie.VideoBitrate)
	}
	if movie.VideoCodec != "h264" || movie.Container != "mkv" || movie.Path != "/media/a movie.mkv" {
		t.Fatalf("video facts = %#v", movie)
	}
	if movie.SizeBytes != 123456789 || movie.RuntimeTicks != 72000000000 {
		t.Fatalf("size/runtime = %d/%d", movie.SizeBytes, movie.RuntimeTicks)
	}
	if movie.SeriesID != "series-1" || len(movie.Genres) != 2 {
		t.Fatalf("series/genres = %#v", movie)
	}
	if movie.DateCreated == nil || !movie.DateCreated.Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Fatalf("date created = %v", movie.DateCreated)
	}
	if len(movie.AudioCodecs) != 2 || movie.AudioCodecs[0] != "aac" || movie.AudioCodecs[1] != "eac3" {
		t.Fatalf("audio codecs = %v", movie.AudioCodecs)
	}

	episode := page.Items[1]
	if episode.SeasonNumber == nil || *episode.SeasonNumber != 1 {
		t.Fatalf("season = %v", episode.SeasonNumber)
	}
	if episode.EpisodeNumber == nil || *episode.EpisodeNumber != 2 {
		t.Fatalf("episode = %v", episode.EpisodeNumber)
	}
	if episode.Width != 0 || episode.DateCreated != nil {
		t.Fatalf("unknown metadata leaked: %#v", episode)
	}
}

func TestItemsLeavesUnknownVideoBitrate(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"Items":[{"Id":"x","Name":"X","Type":"Movie",
			"MediaSources":[{"Bitrate":2500000,"MediaStreams":[{"Type":"Video","Width":1920,"Height":1080}]}]}]}`)
	})
	page, err := client.Items(context.Background(), CatalogQuery{Limit: 10})
	if err != nil {
		t.Fatalf("Items: %v", err)
	}
	// The media source bitrate covers all streams, so it is not a video bitrate
	// fact and must stay unknown rather than feed the low-bitrate rule.
	if page.Items[0].VideoBitrate != 0 {
		t.Fatalf("bitrate = %d, want unknown (0)", page.Items[0].VideoBitrate)
	}
}

func TestItemsRejectsZeroLimit(t *testing.T) {
	called := false
	client, _ := newTestClient(t, func(http.ResponseWriter, *http.Request) {
		called = true
	})
	if _, err := client.Items(context.Background(), CatalogQuery{}); err == nil {
		t.Fatal("Items succeeded with zero limit")
	}
	if called {
		t.Fatal("request made for invalid query")
	}
}

func TestItemsCounts(t *testing.T) {
	client, lastURL := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got, want := r.URL.Path, "/Items/Counts"; got != want {
			t.Errorf("path = %q, want %q", got, want)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"MovieCount":10,"SeriesCount":2,"EpisodeCount":30,"ItemCount":42}`)
	})
	counts, err := client.ItemsCounts(context.Background())
	if err != nil {
		t.Fatalf("ItemsCounts: %v", err)
	}
	if counts.MovieCount != 10 || counts.SeriesCount != 2 || counts.EpisodeCount != 30 || counts.ItemCount != 42 {
		t.Fatalf("counts = %#v", counts)
	}
	if lastURL.Path != "/Items/Counts" {
		t.Fatalf("last path = %q", lastURL.Path)
	}
}

func TestItemImage(t *testing.T) {
	body := []byte("fake-jpeg")
	client, lastURL := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got, want := r.URL.Path, "/Items/item-1/Images/Primary"; got != want {
			t.Errorf("path = %q, want %q", got, want)
		}
		if got, want := r.Header.Get("Accept"), "image/*"; got != want {
			t.Errorf("Accept = %q, want %q", got, want)
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(body)
	})

	image, err := client.ItemImage(context.Background(), "item-1", 0)
	if err != nil {
		t.Fatalf("ItemImage: %v", err)
	}
	if image.ContentType != "image/jpeg" || string(image.Data) != string(body) {
		t.Fatalf("image = %#v", image)
	}
	if got := lastURL.Query().Get("maxWidth"); got != "480" {
		t.Fatalf("maxWidth = %q, want default 480", got)
	}

	if _, err := client.ItemImage(context.Background(), "item-1", 300); err != nil {
		t.Fatalf("ItemImage with width: %v", err)
	}
	if got := lastURL.Query().Get("maxWidth"); got != "300" {
		t.Fatalf("maxWidth = %q, want 300", got)
	}
}

func TestUserImage(t *testing.T) {
	client, lastURL := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got, want := r.URL.Path, "/Users/user-1/Images/Primary"; got != want {
			t.Errorf("path = %q, want %q", got, want)
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("png"))
	})
	image, err := client.UserImage(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("UserImage: %v", err)
	}
	if image.ContentType != "image/png" {
		t.Fatalf("content type = %q", image.ContentType)
	}
	if lastURL.Query().Get("maxWidth") != "" {
		t.Fatalf("user image carried maxWidth: %q", lastURL.RawQuery)
	}
}

func TestImageFetchGuards(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"not":"an image"}`)
	})
	if _, err := client.ItemImage(context.Background(), "item-1", 480); err == nil {
		t.Fatal("ItemImage accepted a non-image content type")
	}

	for _, id := range []string{"", "  ", "a/b", `a\b`} {
		if _, err := client.ItemImage(context.Background(), id, 480); err == nil {
			t.Fatalf("ItemImage accepted id %q", id)
		}
		if _, err := client.UserImage(context.Background(), id); err == nil {
			t.Fatalf("UserImage accepted id %q", id)
		}
	}
}

func TestImageNotFoundMapsToAPIError(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "missing", http.StatusNotFound)
	})
	_, err := client.ItemImage(context.Background(), "gone", 480)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || !apiErr.IsNotFound() {
		t.Fatalf("error = %v, want a 404 APIError", err)
	}
}

func TestImageResponseSizeCap(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		chunk := make([]byte, 1<<20)
		for written := 0; written <= maxImageBytes; written += len(chunk) {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	})
	if _, err := client.ItemImage(context.Background(), "huge", 480); err == nil {
		t.Fatal("ItemImage accepted a body over the cap")
	}
}
