package veeamspc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const maxErrorBody = 4096

// Error is returned for a non-success HTTP status. It never contains request
// headers, so the API key cannot appear in it.
type Error struct {
	StatusCode int
	Method     string
	URL        string // scheme, host and path only; no query
	Message    string // best-effort message from the response body
}

func (e *Error) Error() string {
	s := fmt.Sprintf("veeamspc: %s %s: HTTP %d", e.Method, e.URL, e.StatusCode)
	if e.Message != "" {
		s += ": " + e.Message
	}
	return s
}

// IsUnauthorized reports a 401.
func (e *Error) IsUnauthorized() bool { return e.StatusCode == http.StatusUnauthorized }

// IsForbidden reports a 403.
func (e *Error) IsForbidden() bool { return e.StatusCode == http.StatusForbidden }

// IsNotFound reports a 404.
func (e *Error) IsNotFound() bool { return e.StatusCode == http.StatusNotFound }

// TransportError wraps a failure before any HTTP status (DNS, TLS, timeout).
type TransportError struct{ Err error }

func (e *TransportError) Error() string { return "veeamspc: request failed: " + e.Err.Error() }
func (e *TransportError) Unwrap() error { return e.Err }

// IsTimeout reports whether the failure was a timeout or cancelled context.
func (e *TransportError) IsTimeout() bool {
	var t interface{ Timeout() bool }
	return errors.Is(e.Err, context.DeadlineExceeded) || errors.Is(e.Err, context.Canceled) ||
		(errors.As(e.Err, &t) && t.Timeout())
}

func wrapTransport(err error) error {
	// url.Error repeats the full URL; keep only the cause.
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return &TransportError{Err: err}
}

// CheckResponse returns nil for 2xx; otherwise it reads a bounded part of the
// body, closes it and returns an *Error.
func CheckResponse(resp *http.Response) error {
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	_ = resp.Body.Close()
	return newError(resp, b)
}

func newError(resp *http.Response, body []byte) *Error {
	e := &Error{Message: extractMessage(body)}
	if resp == nil {
		return e
	}
	e.StatusCode = resp.StatusCode
	if resp.Request != nil {
		e.Method = resp.Request.Method
		if u := resp.Request.URL; u != nil {
			e.URL = u.Scheme + "://" + u.Host + u.Path
		}
	}
	return e
}

// extractMessage understands the VSPC shape {"errors":[{"message":..}]} and
// the VBR shape {"message":..}; otherwise it returns trimmed text.
func extractMessage(b []byte) string {
	var v struct {
		Message string `json:"message"`
		Errors  []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if json.Unmarshal(b, &v) == nil {
		if v.Message != "" {
			return v.Message
		}
		var parts []string
		for _, e := range v.Errors {
			if e.Message != "" {
				parts = append(parts, e.Message)
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "; ")
		}
	}
	s := strings.TrimSpace(string(b))
	if len(s) > 300 {
		s = s[:300] + "..."
	}
	return s
}
