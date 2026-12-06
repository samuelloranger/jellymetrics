package jellyfin

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// getBytes performs a raw GET and returns the body and content type. It shares
// auth, timeout and error handling with get; the API key stays in the header.
func (c *Client) getBytes(ctx context.Context, path, accept string, maxBytes int64, opts ...Option) ([]byte, string, error) {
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
		return nil, "", fmt.Errorf("jellyfin: build request for %s: %w", path, err)
	}
	req.Header.Set("Authorization", c.authorizationHeader())
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", c.ua)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("jellyfin: GET %s: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return nil, "", &APIError{
			Method:     http.MethodGet,
			Path:       path,
			StatusCode: resp.StatusCode,
			Body:       tidyErrorBody(body),
		}
	}
	if maxBytes <= 0 {
		maxBytes = maxResponseBytes
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("jellyfin: read %s response: %w", path, err)
	}
	if int64(len(body)) > maxBytes {
		return nil, "", fmt.Errorf("jellyfin: %s response exceeds %d bytes", path, maxBytes)
	}
	return body, resp.Header.Get("Content-Type"), nil
}
