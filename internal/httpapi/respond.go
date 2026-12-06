package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// maxSetupBodyBytes bounds the setup payload. A JSON body with four short
// strings needs a few hundred bytes; 64 KiB is generous and still cheap.
const maxSetupBodyBytes = 64 << 10

// apiError mirrors ApiError in docs/api-contract.md.
type apiError struct {
	Error apiErrorDetail `json:"error"`
}

type apiErrorDetail struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

// writeJSON sends a JSON response. Callers that need a non-200 status call
// WriteHeader first.
func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	if err := encoder.Encode(payload); err != nil {
		// The status line is already sent; nothing useful can be added.
		return
	}
}

// writeError sends the contract's error shape.
func writeError(w http.ResponseWriter, status int, code, message string, fields map[string]string) {
	writeJSON(w, status, apiError{Error: apiErrorDetail{Code: code, Message: message, Fields: fields}})
}

// decodeJSONBody reads one JSON object with a size limit and rejects unknown
// content types so a form post cannot be smuggled in.
func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) error {
	contentType := r.Header.Get("Content-Type")
	if contentType != "" {
		mediaType, _, _ := strings.Cut(contentType, ";")
		if !strings.EqualFold(strings.TrimSpace(mediaType), "application/json") {
			return errUnsupportedMediaType
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)

	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("decode json: %w", err)
	}
	// Exactly one JSON value; trailing bytes are a malformed request.
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("decode json: trailing data after object")
	}
	return nil
}

var errUnsupportedMediaType = errors.New("unsupported media type")
