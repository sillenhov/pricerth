package trade

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrBadQuery matches (errors.Is) an *APIError for a query GGG rejected.
var ErrBadQuery = errors.New("trade API rejected the query")

// ErrNotSent matches (errors.Is) the error of a request that never went out: the limiter held it
// back (a *RateLimitError with Server false), the context ended before it was sent, or it could
// not be built. Any other error may come from a request the server received.
var ErrNotSent = errors.New("trade: request not sent")

// notSent marks err as ErrNotSent; its message and its own chain (a
// *RateLimitError, context.Canceled) stay as they were.
type notSent struct{ err error }

func (e notSent) Error() string   { return e.err.Error() }
func (e notSent) Unwrap() []error { return []error{e.err, ErrNotSent} }

// RateLimitError means a request was not sent (or was refused with 429)
// because of the trade API's rate limits.
type RateLimitError struct {
	Policy string        // e.g. PolicySearch
	Wait   time.Duration // how long until a request would be allowed
	Server bool          // true if the server answered 429
}

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("trade %s rate limited: retry in %s", policyShort(e.Policy), roundUp(e.Wait))
}

// MaintenanceError: the trade site answered with an HTML page and status
// 405, 502, 503 or 504 (its maintenance pages: "405 Not Allowed" from the
// front server for a POST, 503 for the rest). The page itself is not kept.
type MaintenanceError struct {
	// TemporaryGateway distinguishes an isolated upstream error from a
	// service maintenance page or a server request to wait.
	TemporaryGateway bool
	Endpoint         string // "search", "fetch", "exchange"
	Status           int    // HTTP status
}

func (e *MaintenanceError) Error() string {
	return fmt.Sprintf("trade %s: HTTP %d: the trade site is down for maintenance", e.Endpoint, e.Status)
}

// maintenanceStatus are the statuses whose HTML answer is a maintenance
// page.
var maintenanceStatus = map[int]bool{405: true, 502: true, 503: true, 504: true}

// APIError is a non-2xx answer of the trade API, with GGG's error message.
type APIError struct {
	Endpoint string // "search", "fetch", "exchange"
	Status   int    // HTTP status
	Code     int    // GGG error code (2 = invalid query, 3 = rate limit, ...)
	Message  string // GGG's message, e.g. "Unknown filter group: socket_filters"
}

func (e *APIError) Error() string {
	msg := e.Message
	if msg == "" {
		msg = "no message"
	}
	return fmt.Sprintf("trade %s: HTTP %d: %s", e.Endpoint, e.Status, msg)
}

// Is reports ErrBadQuery for 400 responses and GGG's "invalid query" code.
func (e *APIError) Is(target error) bool {
	return target == ErrBadQuery && (e.Status == 400 || e.Code == 2)
}

func policyShort(p string) string {
	s := strings.TrimPrefix(p, "trade-")
	s = strings.TrimSuffix(s, "-request-limit")
	if s == "" {
		return "API"
	}
	return s
}

func roundUp(d time.Duration) time.Duration {
	if r := d % time.Second; r != 0 {
		d += time.Second - r
	}
	return d
}
