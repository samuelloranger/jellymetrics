// Package jellyfin is a small, read-only Jellyfin 12.4.0 HTTP client covering
// the endpoints JellyMetrics needs: server info, users, the activity log and
// live sessions.
//
// The verified 12.4.0 contract (see docs/architecture.md) authenticates with
// `Authorization: MediaBrowser Token="<key>"`. The API key is never placed in a
// URL, never logged and never included in an error string.
package jellyfin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// TicksPerSecond is Jellyfin's media time resolution: one tick is 100ns.
const TicksPerSecond int64 = 10_000_000

const (
	// DefaultTimeout bounds a single request so a wedged Jellyfin instance
	// cannot hold an in-process job open forever.
	DefaultTimeout = 30 * time.Second

	// maxResponseBytes caps a single response body. Catalog sync is the largest
	// payload JellyMetrics ever reads and stays far below this.
	maxResponseBytes = 64 << 20

	// maxErrorBody caps how much of a failing response body is echoed back.
	maxErrorBody = 256

	authScheme = "MediaBrowser"
)

// Config configures a Client.
type Config struct {
	// BaseURL is the Jellyfin server root, e.g. "http://jellyfin:8096" or
	// "https://example.tld/jellyfin". A path prefix is preserved.
	BaseURL string
	// APIKey is the admin-scoped Jellyfin API key.
	APIKey string
	// HTTPClient is optional; DefaultTimeout and no redirects-by-default are
	// applied when nil.
	HTTPClient *http.Client
	// UserAgent is optional; "JellyMetrics" when empty.
	UserAgent string
}

// Client talks to one Jellyfin server. It is safe for concurrent use.
type Client struct {
	base   *url.URL
	apiKey string
	http   *http.Client
	ua     string
}

// NewClient validates cfg and returns a ready client.
func NewClient(cfg Config) (*Client, error) {
	raw := strings.TrimSpace(cfg.BaseURL)
	if raw == "" {
		return nil, errors.New("jellyfin: base URL is required")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("jellyfin: parse base URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("jellyfin: base URL scheme must be http or https, got %q", u.Scheme)
	}
	if u.Host == "" {
		return nil, errors.New("jellyfin: base URL is missing a host")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("jellyfin: base URL must not contain a query or fragment")
	}
	key := strings.TrimSpace(cfg.APIKey)
	if key == "" {
		return nil, errors.New("jellyfin: API key is required")
	}
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: DefaultTimeout}
	}
	ua := strings.TrimSpace(cfg.UserAgent)
	if ua == "" {
		ua = "JellyMetrics"
	}
	// Normalise so path joins cannot produce a double slash.
	u.Path = strings.TrimSuffix(u.Path, "/")
	return &Client{base: u, apiKey: key, http: hc, ua: ua}, nil
}

// BaseURL returns the configured server root without credentials.
func (c *Client) BaseURL() string { return c.base.String() }

// String keeps the API key out of logs.
func (c *Client) String() string { return "jellyfin.Client(" + c.base.String() + ")" }

// authorizationHeader is the verified Jellyfin 12.4.0 authentication header.
// Do not substitute the old MediaBearer scheme.
func (c *Client) authorizationHeader() string {
	return authScheme + ` Token="` + c.apiKey + `"`
}

// Option configures a single request.
type Option func(*url.Values)

// WithQuery sets an additional query parameter on the next request.
func WithQuery(key, value string) Option {
	return func(v *url.Values) { v.Set(key, value) }
}

// APIError is a non-2xx Jellyfin response. It never carries the API key.
type APIError struct {
	Method     string
	Path       string
	StatusCode int
	Body       string
}

func (e *APIError) Error() string {
	msg := fmt.Sprintf("jellyfin: %s %s returned HTTP %d", e.Method, e.Path, e.StatusCode)
	if e.Body != "" {
		msg += ": " + e.Body
	}
	return msg
}

// IsNotFound reports whether the error is an HTTP 404.
func (e *APIError) IsNotFound() bool { return e.StatusCode == http.StatusNotFound }

// IsUnauthorized reports whether Jellyfin rejected the API key.
func (e *APIError) IsUnauthorized() bool {
	return e.StatusCode == http.StatusUnauthorized || e.StatusCode == http.StatusForbidden
}

// get performs a GET request against path (an absolute API path such as
// "/Sessions") and decodes the JSON body into out. out may be nil.
func (c *Client) get(ctx context.Context, path string, out any, opts ...Option) error {
	u := *c.base
	u.Path = c.base.Path + path
	q := url.Values{}
	for _, opt := range opts {
		opt(&q)
	}
	if len(q) > 0 {
		u.RawQuery = q.Encode()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return fmt.Errorf("jellyfin: build request for %s: %w", path, err)
	}
	req.Header.Set("Authorization", c.authorizationHeader())
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.ua)

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("jellyfin: GET %s: %w", path, err)
	}
	defer func() {
		// Drain so the connection can be reused.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		_ = resp.Body.Close()
	}()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return &APIError{
			Method:     http.MethodGet,
			Path:       path,
			StatusCode: resp.StatusCode,
			Body:       tidyErrorBody(body),
		}
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(out); err != nil {
		return fmt.Errorf("jellyfin: decode %s response: %w", path, err)
	}
	return nil
}

// tidyErrorBody collapses a response body into a short single-line snippet.
func tidyErrorBody(b []byte) string {
	s := strings.Join(strings.Fields(string(b)), " ")
	if len(s) > maxErrorBody {
		s = s[:maxErrorBody] + "…"
	}
	return s
}

// ticksToSeconds converts a Jellyfin tick count to whole seconds, rounding
// down. Negative input yields zero.
func TicksToSeconds(ticks int64) int64 {
	if ticks <= 0 {
		return 0
	}
	return ticks / TicksPerSecond
}
