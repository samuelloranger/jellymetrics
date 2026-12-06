package httpapi

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// middleware wraps a handler.
type middleware func(http.Handler) http.Handler

// chain applies middleware so the first argument is the outermost wrapper.
func chain(handler http.Handler, middlewares ...middleware) http.Handler {
	for i := len(middlewares) - 1; i >= 0; i-- {
		handler = middlewares[i](handler)
	}
	return handler
}

// securityHeaders marks every response private and unsniffable. This service
// has no public cacheable content: all data belongs to one household.
func securityHeaders() middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			header := w.Header()
			header.Set("Cache-Control", "no-store")
			header.Set("X-Content-Type-Options", "nosniff")
			header.Set("Referrer-Policy", "no-referrer")
			header.Set("X-Frame-Options", "DENY")
			next.ServeHTTP(w, r)
		})
	}
}

// statusRecorder captures the status code for logging.
type statusRecorder struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (r *statusRecorder) WriteHeader(status int) {
	if r.wrote {
		return
	}
	r.status = status
	r.wrote = true
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if !r.wrote {
		r.WriteHeader(http.StatusOK)
	}
	return r.ResponseWriter.Write(b)
}

// logRequests logs method, path, status, and duration. Bodies, headers, and
// query strings are never logged: they can carry the API key or bootstrap code.
func logRequests(logger *slog.Logger) middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(recorder, r)

			level := slog.LevelInfo
			if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
				level = slog.LevelDebug
			}
			logger.Log(r.Context(), level, "http request",
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", recorder.status),
				slog.Duration("duration", time.Since(start)))
		})
	}
}

// recoverPanics keeps a handler bug from killing the process and still answers
// in the JSON error shape.
func recoverPanics(logger *slog.Logger) middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if recovered := recover(); recovered != nil {
					logger.Error("panic serving request",
						slog.String("method", r.Method),
						slog.String("path", r.URL.Path),
						slog.Any("panic", recovered))
					writeError(w, http.StatusInternalServerError, "internal_error",
						"The server could not handle the request.", nil)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// validateHost rejects malformed Host headers and, when an allowlist is
// configured, hosts outside it. Loopback stays allowed so the distroless
// healthcheck and setup-code tooling work without extra configuration.
func validateHost(allowedHosts []string) middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := validateHostHeader(r.Host); err != nil {
				writeError(w, http.StatusBadRequest, "invalid_host",
					"The request Host header is not valid.", nil)
				return
			}
			if len(allowedHosts) > 0 && !hostAllowed(r.Host, allowedHosts) && !isLoopbackHost(r.Host) {
				writeError(w, http.StatusBadRequest, "invalid_host",
					"The request Host is not allowed by this server.", nil)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// checkOrigin blocks cross-site state changes. There is no app login and no
// CORS: same-origin requests are the only browser path that may mutate state.
func checkOrigin(allowedHosts []string) middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isSafeMethod(r.Method) {
				next.ServeHTTP(w, r)
				return
			}
			if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
				writeError(w, http.StatusForbidden, "origin_rejected",
					"Cross-site state changes are not allowed.", nil)
				return
			}
			origin := r.Header.Get("Origin")
			if origin == "" {
				// Non-browser client (curl, healthcheck, ingestion): no Origin
				// header is expected, and browsers always send one on POST.
				next.ServeHTTP(w, r)
				return
			}
			parsed, err := url.Parse(origin)
			if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
				writeError(w, http.StatusForbidden, "origin_rejected",
					"The request Origin is not valid.", nil)
				return
			}
			if !sameOrigin(parsed, r.Host) && !hostAllowed(parsed.Host, allowedHosts) {
				writeError(w, http.StatusForbidden, "origin_rejected",
					"Cross-site state changes are not allowed.", nil)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func isSafeMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	default:
		return false
	}
}

// sameOrigin compares an Origin URL's authority with the request Host.
//
// When the request Host carries no port (common behind a reverse proxy that sets
// Host without one), the hostname must match and the port is not compared: a
// mismatch cannot forge a different hostname. When Host does carry a port, it
// must match the origin's port (or the scheme default).
func sameOrigin(origin *url.URL, requestHost string) bool {
	requestName, requestPort, err := splitHost(requestHost)
	if err != nil {
		return false
	}
	if !strings.EqualFold(origin.Hostname(), requestName) {
		return false
	}
	if requestPort == "" {
		return true
	}
	originPort := origin.Port()
	if originPort == "" {
		originPort = defaultPort(origin.Scheme)
	}
	return originPort == requestPort
}

func defaultPort(scheme string) string {
	if scheme == "https" {
		return "443"
	}
	return "80"
}

// hostAllowed matches a request or origin host against the configured allowlist.
// An entry with a port must match host and port; an entry without one matches
// any port on that hostname.
func hostAllowed(host string, allowed []string) bool {
	name, port, err := splitHost(host)
	if err != nil {
		return false
	}
	for _, entry := range allowed {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		entryName, entryPort, err := splitHost(entry)
		if err != nil {
			continue
		}
		if !strings.EqualFold(name, entryName) {
			continue
		}
		if entryPort == "" || entryPort == port {
			return true
		}
	}
	return false
}

func isLoopbackHost(host string) bool {
	name, _, err := splitHost(host)
	if err != nil {
		return false
	}
	if strings.EqualFold(name, "localhost") {
		return true
	}
	ip := net.ParseIP(name)
	return ip != nil && ip.IsLoopback()
}

// splitHost returns the hostname and port of a Host header, tolerating a
// missing port and bracketed or bare IPv6 literals.
func splitHost(host string) (name, port string, err error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return "", "", errors.New("empty host")
	}
	if strings.HasPrefix(host, "[") {
		parsed, err := url.Parse("http://" + host)
		if err != nil {
			return "", "", fmt.Errorf("parse bracketed host: %w", err)
		}
		return parsed.Hostname(), parsed.Port(), nil
	}
	if strings.Count(host, ":") > 1 {
		// Bare IPv6 without brackets is not a valid Host header.
		return "", "", errors.New("IPv6 host must be bracketed")
	}
	if idx := strings.LastIndex(host, ":"); idx >= 0 {
		name, port = host[:idx], host[idx+1:]
		if err := validatePort(port); err != nil {
			return "", "", err
		}
		return strings.TrimSuffix(name, "."), port, nil
	}
	return strings.TrimSuffix(host, "."), "", nil
}

func validatePort(port string) error {
	if port == "" {
		return errors.New("empty port")
	}
	value, err := strconv.Atoi(port)
	if err != nil || value < 1 || value > 65535 {
		return fmt.Errorf("invalid port %q", port)
	}
	return nil
}

// validateHostHeader rejects empty, oversized, or otherwise malformed hosts.
// net/http already refuses control characters in headers; this covers the
// semantic gaps (empty host, bogus ports, unbracketed IPv6).
func validateHostHeader(host string) error {
	if host == "" {
		return errors.New("empty host")
	}
	if len(host) > 255 {
		return errors.New("host too long")
	}
	for _, r := range host {
		if r < 0x21 || r > 0x7e {
			return fmt.Errorf("invalid character %q in host", r)
		}
	}
	name, _, err := splitHost(host)
	if err != nil {
		return err
	}
	if name == "" {
		return errors.New("empty hostname")
	}
	if net.ParseIP(name) != nil {
		return nil
	}
	if len(name) > 253 {
		return errors.New("hostname too long")
	}
	for _, label := range strings.Split(name, ".") {
		if label == "" || len(label) > 63 {
			return errors.New("invalid hostname label")
		}
		for _, r := range label {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
				continue
			}
			return fmt.Errorf("invalid character %q in hostname", r)
		}
	}
	return nil
}

// isAPIPath reports whether a path belongs to the private API surface.
func isAPIPath(path string) bool {
	return path == "/api" || strings.HasPrefix(path, "/api/")
}
