package httpapi

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/samuelloranger/jellymetrics/internal/jellyfin"
)

const (
	defaultImageWidth = 480
	maxImageWidth     = 960

	// imageCacheEntries and imageCacheBytes bound the in-process poster cache.
	// Household libraries repeat the same handful of posters on every screen;
	// evicting by least-recent use keeps repeated views off Jellyfin without
	// letting the cache grow with the library.
	imageCacheEntries = 128
	imageCacheBytes   = 8 << 20
	maxCachedImage    = 2 << 20
)

// imageCache is a small LRU over proxied images.
type imageCache struct {
	mu       sync.Mutex
	capacity int
	order    *list.List
	entries  map[string]*list.Element
	bytes    int
}

type cacheEntry struct {
	key   string
	image jellyfin.Image
}

func newImageCache(capacity int) *imageCache {
	if capacity <= 0 {
		capacity = imageCacheEntries
	}
	return &imageCache{
		capacity: capacity,
		order:    list.New(),
		entries:  make(map[string]*list.Element, capacity),
	}
}

func (c *imageCache) get(key string) (jellyfin.Image, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	element, ok := c.entries[key]
	if !ok {
		return jellyfin.Image{}, false
	}
	c.order.MoveToFront(element)
	return element.Value.(*cacheEntry).image, true
}

func (c *imageCache) put(key string, image jellyfin.Image) {
	if len(image.Data) == 0 || len(image.Data) > maxCachedImage {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if element, ok := c.entries[key]; ok {
		previous := element.Value.(*cacheEntry)
		c.bytes -= len(previous.image.Data)
		previous.image = image
		c.bytes += len(image.Data)
		c.order.MoveToFront(element)
	} else {
		element := c.order.PushFront(&cacheEntry{key: key, image: image})
		c.entries[key] = element
		c.bytes += len(image.Data)
	}
	for c.order.Len() > c.capacity || c.bytes > imageCacheBytes {
		back := c.order.Back()
		if back == nil {
			break
		}
		entry := back.Value.(*cacheEntry)
		c.order.Remove(back)
		delete(c.entries, entry.key)
		c.bytes -= len(entry.image.Data)
	}
}

func (h *handlers) itemImage(w http.ResponseWriter, r *http.Request) {
	h.proxyImage(w, r, "item", r.PathValue("id"), parseMaxWidth(r.URL.Query().Get("maxWidth")))
}

func (h *handlers) userImage(w http.ResponseWriter, r *http.Request) {
	h.proxyImage(w, r, "user", r.PathValue("id"), 0)
}

func (h *handlers) proxyImage(w http.ResponseWriter, r *http.Request, kind, id string, maxWidth int) {
	if strings.TrimSpace(id) == "" {
		writeError(w, http.StatusNotFound, "not_found", "No such image.", nil)
		return
	}
	if h.deps.Images == nil {
		h.writeNotConfigured(w, "image")
		return
	}
	key := fmt.Sprintf("%s|%s|%d", kind, id, maxWidth)
	if image, ok := h.imageCache.get(key); ok {
		writeImage(w, image)
		return
	}

	var (
		image jellyfin.Image
		err   error
	)
	if kind == "user" {
		image, err = h.deps.Images.UserImage(r.Context(), id)
	} else {
		image, err = h.deps.Images.ItemImage(r.Context(), id, maxWidth)
	}
	if err != nil {
		h.writeImageError(w, r, err)
		return
	}
	if !isImageContentType(image.ContentType) {
		h.deps.Logger.Warn("image proxy rejected non-image content type",
			"kind", kind, "content_type", image.ContentType)
		writeError(w, http.StatusBadGateway, "image_unavailable", "The image is not available.", nil)
		return
	}
	h.imageCache.put(key, image)
	writeImage(w, image)
}

func (h *handlers) writeImageError(w http.ResponseWriter, r *http.Request, err error) {
	var apiErr *jellyfin.APIError
	switch {
	case errors.Is(err, ErrNotConfigured):
		h.writeNotConfigured(w, "image")
	case errors.As(err, &apiErr) && apiErr.IsNotFound():
		writeError(w, http.StatusNotFound, "not_found", "No such image.", nil)
	case errors.Is(err, context.Canceled), errors.Is(err, r.Context().Err()):
		// The caller went away; there is nobody to answer.
	default:
		h.deps.Logger.Debug("image proxy fetch failed", "error", err.Error())
		writeError(w, http.StatusBadGateway, "image_unavailable", "The image is not available.", nil)
	}
}

func writeImage(w http.ResponseWriter, image jellyfin.Image) {
	w.Header().Set("Content-Type", image.ContentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(image.Data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(image.Data)
}

// parseMaxWidth applies the default and the 960px cap. Malformed values fall
// back to the default instead of failing a poster load.
func parseMaxWidth(raw string) int {
	if raw == "" {
		return defaultImageWidth
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return defaultImageWidth
	}
	if value > maxImageWidth {
		return maxImageWidth
	}
	return value
}

func isImageContentType(value string) bool {
	mediaType, _, _ := strings.Cut(value, ";")
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(mediaType)), "image/")
}
